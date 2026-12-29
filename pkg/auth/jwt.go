package auth

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

var (
	ErrInvalidToken       = errors.New("invalid token format")
	ErrUnsupportedAlg     = errors.New("unsupported signing algorithm")
	ErrInvalidSignature   = errors.New("invalid token signature")
	ErrTokenExpired       = errors.New("token has expired")
	ErrTokenNotYetValid   = errors.New("token not yet valid")
	ErrInvalidIssuer      = errors.New("invalid token issuer")
	ErrInvalidAudience    = errors.New("invalid token audience")
	ErrKeyNotFound        = errors.New("signing key not found in JWKS")
	ErrUnsupportedKeyType = errors.New("unsupported key type in JWKS")
)

// JWTHeader holds common JWT JOSE header fields.
type JWTHeader struct {
	Alg string   `json:"alg"`
	Kid string   `json:"kid,omitempty"`
	Typ string   `json:"typ,omitempty"`
	Jku string   `json:"jku,omitempty"`
	Jwk *JWK     `json:"jwk,omitempty"`
	X5c []string `json:"x5c,omitempty"`
}

// JWTPayload holds standard OIDC / SMART claims.
type JWTPayload struct {
	Issuer    string         `json:"iss,omitempty"`
	Subject   string         `json:"sub,omitempty"`
	Audience  Audience       `json:"aud,omitempty"`
	ExpiresAt int64          `json:"exp,omitempty"`
	NotBefore int64          `json:"nbf,omitempty"`
	IssuedAt  int64          `json:"iat,omitempty"`
	JTI       string         `json:"jti,omitempty"`
	Scope     string         `json:"scope,omitempty"`
	Patient   string         `json:"patient,omitempty"`
	Encounter string         `json:"encounter,omitempty"`
	Extra     map[string]any `json:"-"`
}

// Audience handles 'aud' which can be either a single string or an array of strings in JWTs.
type Audience []string

func (a *Audience) UnmarshalJSON(b []byte) error {
	var single string
	if err := json.Unmarshal(b, &single); err == nil {
		*a = []string{single}
		return nil
	}
	var multi []string
	if err := json.Unmarshal(b, &multi); err == nil {
		*a = multi
		return nil
	}
	return errors.New("audience must be a string or array of strings")
}

func (a Audience) Contains(target string) bool {
	for _, v := range a {
		if v == target {
			return true
		}
	}
	return false
}

// ParsedToken represents a decomposed JWT.
type ParsedToken struct {
	Header       JWTHeader
	Payload      JWTPayload
	RawHeader    []byte
	RawPayload   []byte
	RawSignature []byte
	SignedData   []byte // header + "." + payload
}

const maxJWTBytes = 64 * 1024

// ParseJWT decomposes and unmarshals an untrusted JWT.
func ParseJWT(raw string) (*ParsedToken, error) {
	if len(raw) == 0 || len(raw) > maxJWTBytes {
		return nil, ErrInvalidToken
	}
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return nil, ErrInvalidToken
	}

	headerBytes, err := decodeBase64URL(parts[0])
	if err != nil {
		return nil, fmt.Errorf("%w: invalid header encoding", ErrInvalidToken)
	}

	payloadBytes, err := decodeBase64URL(parts[1])
	if err != nil {
		return nil, fmt.Errorf("%w: invalid payload encoding", ErrInvalidToken)
	}

	sigBytes, err := decodeBase64URL(parts[2])
	if err != nil {
		return nil, fmt.Errorf("%w: invalid signature encoding", ErrInvalidToken)
	}

	var header JWTHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return nil, fmt.Errorf("%w: invalid header JSON", ErrInvalidToken)
	}

	var payload JWTPayload
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return nil, fmt.Errorf("%w: invalid payload JSON", ErrInvalidToken)
	}

	var extra map[string]any
	if err := json.Unmarshal(payloadBytes, &extra); err == nil {
		payload.Extra = extra
	}

	return &ParsedToken{
		Header:       header,
		Payload:      payload,
		RawHeader:    headerBytes,
		RawPayload:   payloadBytes,
		RawSignature: sigBytes,
		SignedData:   []byte(parts[0] + "." + parts[1]),
	}, nil
}

// VerifyClaims checks exp, nbf, iss, and aud against the given expectations.
func (t *ParsedToken) VerifyClaims(expectedIssuer, expectedAudience string, now time.Time) error {
	var audiences []string
	if expectedAudience != "" {
		audiences = []string{expectedAudience}
	}
	return t.VerifyClaimsAudiences(expectedIssuer, audiences, now)
}

// VerifyClaimsAudiences checks exp, nbf, iss, and whether at least one accepted audience matches.
// When expectedAudiences is empty, audience validation is skipped.
func (t *ParsedToken) VerifyClaimsAudiences(expectedIssuer string, expectedAudiences []string, now time.Time) error {
	p := t.Payload

	if p.ExpiresAt <= 0 || now.Unix() >= p.ExpiresAt {
		return ErrTokenExpired
	}

	if p.NotBefore != 0 && now.Unix() < p.NotBefore {
		return ErrTokenNotYetValid
	}

	if expectedIssuer != "" && p.Issuer != expectedIssuer {
		return fmt.Errorf("%w: got %q, expected %q", ErrInvalidIssuer, p.Issuer, expectedIssuer)
	}

	if len(expectedAudiences) > 0 {
		matched := false
		for _, aud := range expectedAudiences {
			if aud != "" && p.Audience.Contains(aud) {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("%w: expected one of %v", ErrInvalidAudience, expectedAudiences)
		}
	}

	return nil
}

func digestForHash(hashAlg crypto.Hash, data []byte) ([]byte, error) {
	switch hashAlg {
	case crypto.SHA256:
		sum := sha256.Sum256(data)
		return sum[:], nil
	case crypto.SHA384:
		sum := sha512.Sum384(data)
		return sum[:], nil
	case crypto.SHA512:
		sum := sha512.Sum512(data)
		return sum[:], nil
	default:
		return nil, fmt.Errorf("%w: hash %v", ErrUnsupportedAlg, hashAlg)
	}
}

// VerifySignature verifies the token's signature against a public key or secret.
func (t *ParsedToken) VerifySignature(key any) error {
	switch t.Header.Alg {
	case "RS256", "RS384", "RS512", "PS256", "PS384", "PS512":
		rsaPub, ok := key.(*rsa.PublicKey)
		if !ok || rsaPub == nil {
			return fmt.Errorf("%w: expected *rsa.PublicKey for %s", ErrUnsupportedKeyType, t.Header.Alg)
		}
		hashAlg := crypto.SHA256
		if strings.HasSuffix(t.Header.Alg, "384") {
			hashAlg = crypto.SHA384
		} else if strings.HasSuffix(t.Header.Alg, "512") {
			hashAlg = crypto.SHA512
		}
		digest, err := digestForHash(hashAlg, t.SignedData)
		if err != nil {
			return err
		}
		if strings.HasPrefix(t.Header.Alg, "PS") {
			if err := rsa.VerifyPSS(rsaPub, hashAlg, digest, t.RawSignature, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthAuto}); err != nil {
				return ErrInvalidSignature
			}
			return nil
		}
		if err := rsa.VerifyPKCS1v15(rsaPub, hashAlg, digest, t.RawSignature); err != nil {
			return ErrInvalidSignature
		}
		return nil

	case "ES256", "ES384", "ES512":
		ecdsaPub, ok := key.(*ecdsa.PublicKey)
		if !ok || ecdsaPub == nil {
			return fmt.Errorf("%w: expected *ecdsa.PublicKey for %s", ErrUnsupportedKeyType, t.Header.Alg)
		}
		var (
			wantCurve elliptic.Curve
			coordLen  int
			hashAlg   crypto.Hash
		)
		switch t.Header.Alg {
		case "ES256":
			wantCurve, coordLen, hashAlg = elliptic.P256(), 32, crypto.SHA256
		case "ES384":
			wantCurve, coordLen, hashAlg = elliptic.P384(), 48, crypto.SHA384
		case "ES512":
			wantCurve, coordLen, hashAlg = elliptic.P521(), 66, crypto.SHA512
		}
		if ecdsaPub.Curve != wantCurve {
			return fmt.Errorf("%w: expected %s curve for %s", ErrUnsupportedKeyType, wantCurve.Params().Name, t.Header.Alg)
		}
		if len(t.RawSignature) != 2*coordLen {
			return ErrInvalidSignature
		}
		digest, err := digestForHash(hashAlg, t.SignedData)
		if err != nil {
			return err
		}
		r := new(big.Int).SetBytes(t.RawSignature[:coordLen])
		s := new(big.Int).SetBytes(t.RawSignature[coordLen:])
		if !ecdsa.Verify(ecdsaPub, digest, r, s) {
			return ErrInvalidSignature
		}
		return nil

	case "HS256":
		secret, ok := key.([]byte)
		if !ok {
			return fmt.Errorf("%w: expected []byte for HS256", ErrUnsupportedKeyType)
		}
		mac := hmac.New(sha256.New, secret)
		mac.Write(t.SignedData)
		expectedSig := mac.Sum(nil)
		if !hmac.Equal(t.RawSignature, expectedSig) {
			return ErrInvalidSignature
		}
		return nil

	default:
		return fmt.Errorf("%w: %s", ErrUnsupportedAlg, t.Header.Alg)
	}
}

// JWK represents a single JSON Web Key from a JWKS set.
type JWK struct {
	Kty    string   `json:"kty"`
	Kid    string   `json:"kid"`
	Use    string   `json:"use,omitempty"`
	KeyOps []string `json:"key_ops,omitempty"`
	Alg    string   `json:"alg,omitempty"`
	N      string   `json:"n,omitempty"`
	E      string   `json:"e,omitempty"`
	Crv    string   `json:"crv,omitempty"`
	X      string   `json:"x,omitempty"`
	Y      string   `json:"y,omitempty"`
}

func (k *JWK) allowsVerify() bool {
	if k.Use != "" && k.Use != "sig" {
		return false
	}
	if len(k.KeyOps) > 0 {
		for _, op := range k.KeyOps {
			if op == "verify" {
				return true
			}
		}
		return false
	}
	return true
}

// JWKSet represents a set of JSON Web Keys (RFC 7517).
type JWKSet struct {
	Keys []JWK `json:"keys"`
}

// PublicKey parses a JWK into a standard Go crypto.PublicKey.
func (k *JWK) PublicKey() (crypto.PublicKey, error) {
	switch k.Kty {
	case "RSA":
		nBytes, err := decodeBase64URL(k.N)
		if err != nil || len(nBytes) == 0 {
			return nil, fmt.Errorf("invalid RSA modulus n: %w", err)
		}
		eBytes, err := decodeBase64URL(k.E)
		if err != nil || len(eBytes) == 0 || len(eBytes) > 4 {
			return nil, fmt.Errorf("invalid RSA exponent e: %w", err)
		}

		var eInt int
		if len(eBytes) < 4 {
			buf := make([]byte, 4)
			copy(buf[4-len(eBytes):], eBytes)
			eInt = int(binary.BigEndian.Uint32(buf))
		} else {
			eInt = int(binary.BigEndian.Uint32(eBytes))
		}
		if eInt < 3 || eInt%2 == 0 {
			return nil, fmt.Errorf("invalid RSA public exponent: %d", eInt)
		}

		return &rsa.PublicKey{
			N: new(big.Int).SetBytes(nBytes),
			E: eInt,
		}, nil

	case "EC":
		var curve elliptic.Curve
		var coordLen int
		switch k.Crv {
		case "P-256":
			curve = elliptic.P256()
			coordLen = 32
		case "P-384":
			curve = elliptic.P384()
			coordLen = 48
		case "P-521":
			curve = elliptic.P521()
			coordLen = 66
		default:
			return nil, fmt.Errorf("unsupported EC curve: %s", k.Crv)
		}
		xBytes, err := decodeBase64URL(k.X)
		if err != nil {
			return nil, fmt.Errorf("invalid EC x coordinate: %w", err)
		}
		yBytes, err := decodeBase64URL(k.Y)
		if err != nil {
			return nil, fmt.Errorf("invalid EC y coordinate: %w", err)
		}
		if len(xBytes) == coordLen+1 && xBytes[0] == 0 {
			xBytes = xBytes[1:]
		}
		if len(yBytes) == coordLen+1 && yBytes[0] == 0 {
			yBytes = yBytes[1:]
		}
		if len(xBytes) == 0 || len(xBytes) > coordLen {
			return nil, fmt.Errorf("invalid EC x coordinate length: %d", len(xBytes))
		}
		if len(yBytes) == 0 || len(yBytes) > coordLen {
			return nil, fmt.Errorf("invalid EC y coordinate length: %d", len(yBytes))
		}
		// Uncompressed ANSI X9.62 format: 0x04 || X || Y
		uncompressed := make([]byte, 1+2*coordLen)
		uncompressed[0] = 0x04
		copy(uncompressed[1+coordLen-len(xBytes):1+coordLen], xBytes)
		copy(uncompressed[1+2*coordLen-len(yBytes):1+2*coordLen], yBytes)

		return ecdsa.ParseUncompressedPublicKey(curve, uncompressed)

	default:
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedKeyType, k.Kty)
	}
}

// FindKey locates a signing key matching kid. If kid is empty and only one signing key exists, returns that key.
func (set *JWKSet) FindKey(kid string) (*JWK, error) {
	return set.FindKeyForAlg(kid, "")
}

// FindKeyForAlg locates a signing key matching kid and, when alg is non-empty and the JWK
// specifies an alg, ensures the algorithms agree.
func (set *JWKSet) FindKeyForAlg(kid, alg string) (*JWK, error) {
	if len(set.Keys) == 0 {
		return nil, ErrKeyNotFound
	}
	matchesAlg := func(k *JWK) bool {
		return alg == "" || k.Alg == "" || k.Alg == alg
	}
	if kid == "" {
		var sigKey *JWK
		count := 0
		for i := range set.Keys {
			if !set.Keys[i].allowsVerify() || !matchesAlg(&set.Keys[i]) {
				continue
			}
			sigKey = &set.Keys[i]
			count++
		}
		if count == 1 {
			return sigKey, nil
		}
		return nil, ErrKeyNotFound
	}
	for i := range set.Keys {
		if set.Keys[i].Kid == kid {
			if !set.Keys[i].allowsVerify() || !matchesAlg(&set.Keys[i]) {
				continue
			}
			return &set.Keys[i], nil
		}
	}
	return nil, ErrKeyNotFound
}

func decodeBase64URL(s string) ([]byte, error) {
	// Support unpadded or padded base64url
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

// SignRS256WithX5C creates a compact RS256 JWS string carrying an RFC 7515 §4.1.6 x5c certificate chain header.
func SignRS256WithX5C(payload map[string]any, priv *rsa.PrivateKey, x5c []string) (string, error) {
	if priv == nil {
		return "", errors.New("nil RSA private key")
	}
	hdr := map[string]any{
		"alg": "RS256",
		"x5c": x5c,
	}
	hdrJSON, err := json.Marshal(hdr)
	if err != nil {
		return "", err
	}
	payJSON, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	signingInput := base64.RawURLEncoding.EncodeToString(hdrJSON) + "." + base64.RawURLEncoding.EncodeToString(payJSON)
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// SignRS384 creates a compact RS384 JWS string (used by HL7 CDS Hooks 2.0 & SMART Backend Services).
func SignRS384(payload map[string]any, priv *rsa.PrivateKey, kid string) (string, error) {
	if priv == nil {
		return "", errors.New("nil RSA private key")
	}
	hdr := map[string]any{
		"alg": "RS384",
		"typ": "JWT",
	}
	if strings.TrimSpace(kid) != "" {
		hdr["kid"] = strings.TrimSpace(kid)
	}
	hdrJSON, err := json.Marshal(hdr)
	if err != nil {
		return "", err
	}
	payJSON, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	signingInput := base64.RawURLEncoding.EncodeToString(hdrJSON) + "." + base64.RawURLEncoding.EncodeToString(payJSON)
	digest := sha512.Sum384([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA384, digest[:])
	if err != nil {
		return "", err
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}
