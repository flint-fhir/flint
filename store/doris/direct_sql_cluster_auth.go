package doris

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
)

const (
	dorisNSOAuthAuthCode = "_oauth_auth_code"
	dorisNSOAuthRefresh  = "_oauth_refresh_token"
	dorisNSOAuthRevoked  = "_oauth_revoked_token"
	dorisNSReplayNonce   = "_replay_nonce"
)

func (s *Store) getOrCreateClusterSecretSQL(ctx context.Context, key string, generate func() ([]byte, error)) ([]byte, error) {
	secretTbl, err := s.clusterTableRef("fhir_cluster_secret")
	if err != nil {
		return nil, err
	}
	readSecret := func() ([]byte, bool, error) {
		rows, qErr := s.queryDorisSQL(ctx, fmt.Sprintf(`SELECT COALESCE(secret_bytes_hex, '') FROM %s WHERE secret_key = ? LIMIT 1`, secretTbl), key)
		if qErr != nil {
			return nil, false, qErr
		}
		defer func() { _ = rows.Close() }()
		if !rows.Next() {
			return nil, false, rows.Err()
		}
		var hexVal string
		if sErr := rows.Scan(&hexVal); sErr != nil {
			return nil, false, sErr
		}
		b, dErr := hex.DecodeString(strings.TrimSpace(hexVal))
		if dErr != nil || len(b) == 0 {
			return nil, false, nil
		}
		return b, true, nil
	}

	if b, ok, err := readSecret(); err != nil {
		return nil, err
	} else if ok {
		return b, nil
	}
	if generate == nil {
		return nil, store.ErrNotFound
	}

	rel, err := s.acquireRowLock(ctx, "secret:"+key)
	if err != nil {
		return nil, err
	}
	defer rel()

	if b, ok, err := readSecret(); err != nil {
		return nil, err
	} else if ok {
		return b, nil
	}

	genBytes, err := generate()
	if err != nil {
		return nil, err
	}
	stored := append([]byte(nil), genBytes...)
	if err := s.execDorisSQL(ctx, fmt.Sprintf(`INSERT INTO %s (secret_key, secret_bytes_hex, created_at) VALUES (?, ?, ?)`, secretTbl),
		key, hex.EncodeToString(stored), time.Now().UTC()); err != nil {
		return nil, err
	}
	return stored, nil
}

func (s *Store) readClusterStateRawSQL(ctx context.Context, csTbl, namespace, key string) (store.ClusterStateRecord, bool, error) {
	q := fmt.Sprintf(
		`SELECT tenant_id, secondary_key, value_hex, version, expires_at, updated_at FROM %s WHERE namespace = ? AND state_key = ? LIMIT 1`,
		csTbl,
	)
	rows, err := s.queryDorisSQL(ctx, q, namespace, key)
	if err != nil {
		return store.ClusterStateRecord{}, false, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return store.ClusterStateRecord{}, false, rows.Err()
	}
	var (
		rec                    store.ClusterStateRecord
		valueHex               string
		rawExpires, rawUpdated any
	)
	rec.Namespace = namespace
	rec.Key = key
	if err := rows.Scan(&rec.TenantID, &rec.SecondaryKey, &valueHex, &rec.Version, &rawExpires, &rawUpdated); err != nil {
		return store.ClusterStateRecord{}, false, err
	}
	valBytes, _ := hex.DecodeString(strings.TrimSpace(valueHex))
	if valBytes == nil {
		valBytes = []byte{}
	}
	rec.Value = valBytes
	if rawExpires != nil {
		if t := parseDorisTime(rawExpires); !t.IsZero() {
			rec.ExpiresAt = &t
		}
	}
	rec.UpdatedAt = parseDorisTime(rawUpdated)
	return rec, true, nil
}

func (s *Store) putClusterStateSQL(ctx context.Context, rec store.ClusterStateRecord) (store.ClusterStateRecord, error) {
	rel, err := s.acquireRowLock(ctx, "cs:"+rec.Namespace+":"+rec.Key)
	if err != nil {
		return store.ClusterStateRecord{}, err
	}
	defer rel()

	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return store.ClusterStateRecord{}, err
	}
	existing, exists, err := s.readClusterStateRawSQL(ctx, csTbl, rec.Namespace, rec.Key)
	if err != nil {
		return store.ClusterStateRecord{}, err
	}
	ver := int64(1)
	if exists {
		ver = existing.Version + 1
	}
	stored := cloneDorisClusterState(rec)
	if stored.Value == nil {
		stored.Value = []byte{}
	}
	stored.Version = ver
	stored.UpdatedAt = time.Now().UTC()
	if err := s.execDorisSQL(ctx, fmt.Sprintf(`INSERT INTO %s (namespace, state_key, tenant_id, secondary_key, value_hex, version, expires_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, csTbl),
		stored.Namespace, stored.Key, stored.TenantID, stored.SecondaryKey, hex.EncodeToString(stored.Value), stored.Version, nullableTimeArg(stored.ExpiresAt), stored.UpdatedAt); err != nil {
		return store.ClusterStateRecord{}, err
	}
	return cloneDorisClusterState(stored), nil
}

func (s *Store) getClusterStateSQL(ctx context.Context, namespace, key string) (*store.ClusterStateRecord, bool, error) {
	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return nil, false, err
	}
	rec, ok, err := s.readClusterStateRawSQL(ctx, csTbl, namespace, key)
	if err != nil || !ok {
		return nil, false, err
	}
	if isDorisClusterStateExpired(rec, time.Now().UTC()) {
		return nil, false, nil
	}
	cp := cloneDorisClusterState(rec)
	return &cp, true, nil
}

func (s *Store) getClusterStateBySecondarySQL(ctx context.Context, namespace, secondaryKey string) (*store.ClusterStateRecord, bool, error) {
	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return nil, false, err
	}
	q := fmt.Sprintf(
		`SELECT state_key, tenant_id, value_hex, version, expires_at, updated_at FROM %s WHERE namespace = ? AND secondary_key = ?`,
		csTbl,
	)
	rows, err := s.queryDorisSQL(ctx, q, namespace, secondaryKey)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = rows.Close() }()

	now := time.Now().UTC()
	var best *store.ClusterStateRecord
	for rows.Next() {
		var (
			rec                    store.ClusterStateRecord
			valueHex               string
			rawExpires, rawUpdated any
		)
		rec.Namespace = namespace
		rec.SecondaryKey = secondaryKey
		if err := rows.Scan(&rec.Key, &rec.TenantID, &valueHex, &rec.Version, &rawExpires, &rawUpdated); err != nil {
			return nil, false, err
		}
		valBytes, _ := hex.DecodeString(strings.TrimSpace(valueHex))
		if valBytes == nil {
			valBytes = []byte{}
		}
		rec.Value = valBytes
		if rawExpires != nil {
			if t := parseDorisTime(rawExpires); !t.IsZero() {
				rec.ExpiresAt = &t
			}
		}
		rec.UpdatedAt = parseDorisTime(rawUpdated)
		if isDorisClusterStateExpired(rec, now) {
			continue
		}
		if best == nil || rec.UpdatedAt.After(best.UpdatedAt) || (rec.UpdatedAt.Equal(best.UpdatedAt) && rec.Key < best.Key) {
			cp := cloneDorisClusterState(rec)
			best = &cp
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	if best == nil {
		return nil, false, nil
	}
	return best, true, nil
}

func (s *Store) compareAndSwapClusterStateSQL(ctx context.Context, expectedVersion int64, rec store.ClusterStateRecord) (store.ClusterStateRecord, bool, error) {
	rel, err := s.acquireRowLock(ctx, "cs:"+rec.Namespace+":"+rec.Key)
	if err != nil {
		return store.ClusterStateRecord{}, false, err
	}
	defer rel()

	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return store.ClusterStateRecord{}, false, err
	}
	now := time.Now().UTC()
	existing, exists, err := s.readClusterStateRawSQL(ctx, csTbl, rec.Namespace, rec.Key)
	if err != nil {
		return store.ClusterStateRecord{}, false, err
	}
	if exists && isDorisClusterStateExpired(existing, now) {
		exists = false
	}
	if expectedVersion == 0 {
		if exists {
			return store.ClusterStateRecord{}, false, nil
		}
	} else {
		if !exists || existing.Version != expectedVersion {
			return store.ClusterStateRecord{}, false, nil
		}
	}

	stored := cloneDorisClusterState(rec)
	if stored.Value == nil {
		stored.Value = []byte{}
	}
	stored.Version = expectedVersion + 1
	stored.UpdatedAt = now
	if err := s.execDorisSQL(ctx, fmt.Sprintf(`INSERT INTO %s (namespace, state_key, tenant_id, secondary_key, value_hex, version, expires_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, csTbl),
		stored.Namespace, stored.Key, stored.TenantID, stored.SecondaryKey, hex.EncodeToString(stored.Value), stored.Version, nullableTimeArg(stored.ExpiresAt), stored.UpdatedAt); err != nil {
		return store.ClusterStateRecord{}, false, err
	}
	return cloneDorisClusterState(stored), true, nil
}

func (s *Store) consumeClusterStateSQL(ctx context.Context, namespace, key string) (*store.ClusterStateRecord, bool, error) {
	rel, err := s.acquireRowLock(ctx, "cs:"+namespace+":"+key)
	if err != nil {
		return nil, false, err
	}
	defer rel()

	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return nil, false, err
	}
	rec, ok, err := s.readClusterStateRawSQL(ctx, csTbl, namespace, key)
	if err != nil || !ok {
		return nil, false, err
	}
	if err := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE namespace = ? AND state_key = ?`, csTbl), namespace, key); err != nil {
		return nil, false, err
	}
	if isDorisClusterStateExpired(rec, time.Now().UTC()) {
		return nil, false, nil
	}
	cp := cloneDorisClusterState(rec)
	return &cp, true, nil
}

func (s *Store) deleteClusterStateSQL(ctx context.Context, namespace, key string) (bool, error) {
	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return false, err
	}
	_, ok, err := s.readClusterStateRawSQL(ctx, csTbl, namespace, key)
	if err != nil {
		return false, err
	}
	if err := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE namespace = ? AND state_key = ?`, csTbl), namespace, key); err != nil {
		return false, err
	}
	return ok, nil
}

func (s *Store) listClusterStatesSQL(ctx context.Context, namespace, tenantID string) ([]store.ClusterStateRecord, error) {
	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return nil, err
	}
	conds := []string{"namespace = ?"}
	args := []any{namespace}
	if tenantID != "" {
		conds = append(conds, "tenant_id = ?")
		args = append(args, tenantID)
	}
	q := fmt.Sprintf(
		`SELECT state_key, tenant_id, secondary_key, value_hex, version, expires_at, updated_at FROM %s WHERE %s ORDER BY state_key ASC`,
		csTbl, strings.Join(conds, " AND "),
	)
	rows, err := s.queryDorisSQL(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	now := time.Now().UTC()
	var out []store.ClusterStateRecord
	for rows.Next() {
		var (
			rec                    store.ClusterStateRecord
			valueHex               string
			rawExpires, rawUpdated any
		)
		rec.Namespace = namespace
		if err := rows.Scan(&rec.Key, &rec.TenantID, &rec.SecondaryKey, &valueHex, &rec.Version, &rawExpires, &rawUpdated); err != nil {
			return nil, err
		}
		valBytes, _ := hex.DecodeString(strings.TrimSpace(valueHex))
		if valBytes == nil {
			valBytes = []byte{}
		}
		rec.Value = valBytes
		if rawExpires != nil {
			if t := parseDorisTime(rawExpires); !t.IsZero() {
				rec.ExpiresAt = &t
			}
		}
		rec.UpdatedAt = parseDorisTime(rawUpdated)
		if isDorisClusterStateExpired(rec, now) {
			continue
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *Store) saveAuthCodeSQL(ctx context.Context, rawCode string, rec store.OAuthAuthCodeRecord) error {
	payload, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	_, err = s.PutClusterState(ctx, store.ClusterStateRecord{
		Namespace: dorisNSOAuthAuthCode,
		Key:       hashToken(rawCode),
		TenantID:  rec.TenantID,
		Value:     payload,
		ExpiresAt: nullablePtrTime(rec.ExpiresAt),
	})
	return err
}

func (s *Store) consumeAuthCodeSQL(ctx context.Context, rawCode string) (store.OAuthAuthCodeRecord, bool, error) {
	cs, ok, err := s.ConsumeClusterState(ctx, dorisNSOAuthAuthCode, hashToken(rawCode))
	if err != nil || !ok || cs == nil {
		return store.OAuthAuthCodeRecord{}, false, err
	}
	var rec store.OAuthAuthCodeRecord
	if err := json.Unmarshal(cs.Value, &rec); err != nil {
		return store.OAuthAuthCodeRecord{}, false, err
	}
	if !rec.ExpiresAt.IsZero() && time.Now().UTC().After(rec.ExpiresAt) {
		return store.OAuthAuthCodeRecord{}, false, nil
	}
	return rec, true, nil
}

func (s *Store) saveRefreshTokenSQL(ctx context.Context, rawToken string, rec store.OAuthRefreshTokenRecord) error {
	payload, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	_, err = s.PutClusterState(ctx, store.ClusterStateRecord{
		Namespace: dorisNSOAuthRefresh,
		Key:       hashToken(rawToken),
		TenantID:  rec.TenantID,
		Value:     payload,
		ExpiresAt: nullablePtrTime(rec.ExpiresAt),
	})
	return err
}

func (s *Store) peekRefreshTokenSQL(ctx context.Context, rawToken string) (store.OAuthRefreshTokenRecord, bool, error) {
	cs, ok, err := s.GetClusterState(ctx, dorisNSOAuthRefresh, hashToken(rawToken))
	if err != nil || !ok || cs == nil {
		return store.OAuthRefreshTokenRecord{}, false, err
	}
	var rec store.OAuthRefreshTokenRecord
	if err := json.Unmarshal(cs.Value, &rec); err != nil {
		return store.OAuthRefreshTokenRecord{}, false, err
	}
	if !rec.ExpiresAt.IsZero() && time.Now().UTC().After(rec.ExpiresAt) {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	return rec, true, nil
}

func (s *Store) consumeRefreshTokenSQL(ctx context.Context, rawToken string) (store.OAuthRefreshTokenRecord, bool, error) {
	cs, ok, err := s.ConsumeClusterState(ctx, dorisNSOAuthRefresh, hashToken(rawToken))
	if err != nil || !ok || cs == nil {
		return store.OAuthRefreshTokenRecord{}, false, err
	}
	var rec store.OAuthRefreshTokenRecord
	if err := json.Unmarshal(cs.Value, &rec); err != nil {
		return store.OAuthRefreshTokenRecord{}, false, err
	}
	if !rec.ExpiresAt.IsZero() && time.Now().UTC().After(rec.ExpiresAt) {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	return rec, true, nil
}

func (s *Store) revokeTokenSQL(ctx context.Context, rawToken string, ttl time.Duration) error {
	h := hashToken(rawToken)
	if _, err := s.DeleteClusterState(ctx, dorisNSOAuthRefresh, h); err != nil {
		return err
	}
	exp := time.Now().UTC().Add(ttl)
	_, err := s.PutClusterState(ctx, store.ClusterStateRecord{
		Namespace: dorisNSOAuthRevoked,
		Key:       h,
		Value:     []byte{1},
		ExpiresAt: &exp,
	})
	return err
}

func (s *Store) isTokenRevokedSQL(ctx context.Context, rawToken string) (bool, error) {
	_, ok, err := s.GetClusterState(ctx, dorisNSOAuthRevoked, hashToken(rawToken))
	return ok, err
}

func (s *Store) claimNonceSQL(ctx context.Context, nonceKey string, ttl time.Duration) (bool, error) {
	exp := time.Now().UTC().Add(ttl)
	_, swapped, err := s.CompareAndSwapClusterState(ctx, 0, store.ClusterStateRecord{
		Namespace: dorisNSReplayNonce,
		Key:       hashToken("nonce:" + nonceKey),
		Value:     []byte{1},
		ExpiresAt: &exp,
	})
	return swapped, err
}
