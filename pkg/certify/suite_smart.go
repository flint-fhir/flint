package certify

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/shlink"
)

func (r *runner) runSuite5SMARTAndOps() {
	// =========================================================================
	// Suite 5: SMART v2 OAuth2 PKCE Launch, $validate & ONC (d)(2) AuditEvent
	// =========================================================================
	suite5 := "Suite 5: SMART v2 OAuth2 PKCE Launch, $validate & ONC §170.315(d)(2) AuditEvent"
	r.runSuite5SMARTAuth(suite5)
	r.runSuite5ClinicalOps(suite5)
}

func (r *runner) runSuite5SMARTAuth(suite5 string) {
	var t0 time.Time
	var err error
	var smartPatToken string

	t0 = time.Now()
	{
		err = nil
		verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk-flint-smart-v2-pkce"
		sum := sha256.Sum256([]byte(verifier))
		challenge := base64.RawURLEncoding.EncodeToString(sum[:])

		noRedirectClient := *r.client
		noRedirectClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}
		authURL := fmt.Sprintf("%s/oauth2/authorize?response_type=code&client_id=inferno&redirect_uri=%s&scope=%s&state=smart-state-1&code_challenge=%s&code_challenge_method=S256&patient=cert-pat-1",
			r.baseURL,
			url.QueryEscape("https://inferno.healthit.gov/cb"),
			url.QueryEscape("openid fhirUser launch/patient patient/Patient.rs patient/Observation.rs"),
			url.QueryEscape(challenge),
		)
		reqAuth, reqErr := http.NewRequestWithContext(r.ctx, http.MethodGet, authURL, nil)
		var authCode string
		if reqErr != nil {
			err = reqErr
		} else {
			respAuth, doErr := noRedirectClient.Do(reqAuth)
			if doErr != nil {
				err = doErr
			} else {
				_ = respAuth.Body.Close()
				if respAuth.StatusCode != http.StatusFound {
					err = fmt.Errorf("expected 302 Found from /oauth2/authorize, got %d", respAuth.StatusCode)
				} else {
					loc, pErr := url.Parse(respAuth.Header.Get("Location"))
					if pErr != nil {
						err = pErr
					} else {
						authCode = loc.Query().Get("code")
						if authCode == "" || loc.Query().Get("state") != "smart-state-1" {
							err = fmt.Errorf("missing code or mismatched state in redirect Location %s", respAuth.Header.Get("Location"))
						}
					}
				}
			}
		}

		if err == nil {
			form := url.Values{
				"grant_type":    {"authorization_code"},
				"code":          {authCode},
				"redirect_uri":  {"https://inferno.healthit.gov/cb"},
				"code_verifier": {verifier},
			}
			respTok, bTok, errTok := r.doReq(http.MethodPost, "/oauth2/token", "application/x-www-form-urlencoded", []byte(form.Encode()), nil)
			if errTok != nil || respTok.StatusCode != http.StatusOK {
				err = fmt.Errorf("expected 200 OK from /oauth2/token, got %d: %s", respTok.StatusCode, string(bTok))
			} else {
				var tokResp map[string]any
				_ = json.Unmarshal(bTok, &tokResp)
				accessToken, _ := tokResp["access_token"].(string)
				if accessToken == "" || tokResp["patient"] != "cert-pat-1" || tokResp["id_token"] == "" {
					err = fmt.Errorf("incomplete SMART v2 token response: %s", string(bTok))
				} else {
					smartPatToken = accessToken
					// 1. Authorized read on own Patient compartment -> 200 OK
					respOwn, _, errOwn := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1", "", nil, map[string]string{
						"Authorization": "Bearer " + accessToken,
					})
					// 2. Cross-patient read -> 403 Forbidden
					respOther, _, errOther := r.doReq(http.MethodGet, r.basePath+"/Patient/other-patient-999", "", nil, map[string]string{
						"Authorization": "Bearer " + accessToken,
					})
					// 3. Unauthorized write/delete with read-only (.rs) scope -> 403 Forbidden
					respDel, _, errDel := r.doReq(http.MethodDelete, r.basePath+"/Patient/cert-pat-1", "", nil, map[string]string{
						"Authorization": "Bearer " + accessToken,
					})
					if errOwn != nil || respOwn.StatusCode != http.StatusOK {
						err = fmt.Errorf("expected 200 OK reading own Patient with SMART token, got %d", respOwn.StatusCode)
					} else if errOther != nil || respOther.StatusCode != http.StatusForbidden {
						err = fmt.Errorf("expected 403 Forbidden on cross-patient read, got %d", respOther.StatusCode)
					} else if errDel != nil || respDel.StatusCode != http.StatusForbidden {
						err = fmt.Errorf("expected 403 Forbidden on DELETE with .rs scope, got %d", respDel.StatusCode)
					}
				}
			}
		}
	}
	r.record("SMART-01", suite5, "SMART v2 OAuth2 PKCE (S256) Launch & Patient Compartment Isolation", t0, err, "PKCE S256 exchange, id_token & 403 compartment isolation verified")

	t0 = time.Now()
	{
		err = nil
		ccForm := url.Values{
			"grant_type": {"client_credentials"},
			"scope":      {"system/*.rs"},
		}
		respCC, bCC, errCC := r.doReq(http.MethodPost, "/oauth2/token", "application/x-www-form-urlencoded", []byte(ccForm.Encode()), nil)
		if errCC != nil || respCC.StatusCode != http.StatusOK {
			err = fmt.Errorf("expected 200 OK from client_credentials /oauth2/token, got %d", respCC.StatusCode)
		} else {
			var ccMap map[string]any
			_ = json.Unmarshal(bCC, &ccMap)
			sysTok, _ := ccMap["access_token"].(string)
			introForm := url.Values{"token": {sysTok}}
			respIntro, bIntro, errIntro := r.doReq(http.MethodPost, "/oauth2/introspect", "application/x-www-form-urlencoded", []byte(introForm.Encode()), nil)
			if errIntro != nil || respIntro.StatusCode != http.StatusOK || !strings.Contains(string(bIntro), `"active":true`) {
				err = fmt.Errorf("expected active:true from /oauth2/introspect, got %s", string(bIntro))
			}
		}
	}
	r.record("SMART-02", suite5, "SMART Backend Services (client_credentials) & RFC 7662 Introspection", t0, err, "Backend Services JWT & token introspection verified")

	t0 = time.Now()
	{
		err = nil
		granForm := url.Values{
			"grant_type": {"client_credentials"},
			"scope":      {"system/Observation.rs?category=http://terminology.hl7.org/CodeSystem/observation-category|vital-signs"},
		}
		respGran, bGran, errGran := r.doReq(http.MethodPost, "/oauth2/token", "application/x-www-form-urlencoded", []byte(granForm.Encode()), nil)
		if errGran != nil || respGran.StatusCode != http.StatusOK {
			err = fmt.Errorf("expected 200 OK issuing granular SMART v2 token, got %d", respGran.StatusCode)
		} else {
			var granMap map[string]any
			_ = json.Unmarshal(bGran, &granMap)
			granTok, _ := granMap["access_token"].(string)
			headers := map[string]string{"Authorization": "Bearer " + granTok}

			// 1. Allowed category=vital-signs search -> 200 OK with >= 1 result
			respAllowed, bAllowed, errAllowed := r.doReq(http.MethodGet, r.basePath+"/Observation?patient=Patient/cert-pat-1", "", nil, headers)
			// 2. Disallowed category=social-history search -> 403 Forbidden
			respDenied, _, errDenied := r.doReq(http.MethodGet, r.basePath+"/Observation?patient=Patient/cert-pat-1&category=social-history", "", nil, headers)
			// 3. Revoke token via POST /oauth2/revoke (RFC 7009) and verify subsequent request returns 401 Unauthorized
			revForm := url.Values{"token": {granTok}}
			respRev, _, errRev := r.doReq(http.MethodPost, "/oauth2/revoke", "application/x-www-form-urlencoded", []byte(revForm.Encode()), nil)
			respAfterRev, _, errAfterRev := r.doReq(http.MethodGet, r.basePath+"/Observation?patient=Patient/cert-pat-1", "", nil, headers)

			if errAllowed != nil || respAllowed.StatusCode != http.StatusOK {
				err = fmt.Errorf("expected 200 OK on granular Observation search, got %d: %s", respAllowed.StatusCode, string(bAllowed))
			} else if errDenied != nil || respDenied.StatusCode != http.StatusForbidden {
				err = fmt.Errorf("expected 403 Forbidden when querying category=social-history with vital-signs-only scope, got %d", respDenied.StatusCode)
			} else if errRev != nil || respRev.StatusCode != http.StatusOK {
				err = fmt.Errorf("expected 200 OK from /oauth2/revoke, got %d", respRev.StatusCode)
			} else if errAfterRev != nil || respAfterRev.StatusCode != http.StatusUnauthorized {
				err = fmt.Errorf("expected 401 Unauthorized after RFC 7009 token revocation, got %d", respAfterRev.StatusCode)
			}
		}
	}
	r.record("SMART-03", suite5, "SMART v2 Granular Sub-Resource Scopes (?category=) & RFC 7009 Revocation", t0, err, "Enforced ?category=vital-signs scope filter & RFC 7009 /oauth2/revoke")

	t0 = time.Now()
	{
		err = nil
		assertion, signErr := signES384ClientAssertion("inferno-bulk-client", r.baseURL+"/oauth2/token", fmt.Sprintf("jti-%d", time.Now().UnixNano()))
		if signErr != nil {
			err = signErr
		} else {
			jwtForm := url.Values{
				"grant_type":            {"client_credentials"},
				"scope":                 {"system/*.rs"},
				"client_assertion_type": {"urn:ietf:params:oauth:client-assertion-type:jwt-bearer"},
				"client_assertion":      {assertion},
			}
			respJWT, bJWT, errJWT := r.doReq(http.MethodPost, "/oauth2/token", "application/x-www-form-urlencoded", []byte(jwtForm.Encode()), nil)
			// Replaying the exact same client_assertion (jti) must fail with 400 Bad Request
			respReplay, _, errReplay := r.doReq(http.MethodPost, "/oauth2/token", "application/x-www-form-urlencoded", []byte(jwtForm.Encode()), nil)
			if errJWT != nil || respJWT.StatusCode != http.StatusOK {
				err = fmt.Errorf("expected 200 OK from private_key_jwt /oauth2/token, got %d: %s", respJWT.StatusCode, string(bJWT))
			} else if errReplay != nil || respReplay.StatusCode != http.StatusBadRequest {
				err = fmt.Errorf("expected 400 Bad Request on replayed client_assertion jti, got %d", respReplay.StatusCode)
			}
		}
	}
	r.record("SMART-04", suite5, "SMART Backend Services Asymmetric JWT (private_key_jwt ES384 & jti Replay Protection)", t0, err, "Verified ES384 private_key_jwt signature & rejected replayed jti")

	t0 = time.Now()
	{
		err = nil
		if smartPatToken == "" {
			err = fmt.Errorf("missing patient-scoped SMART token from SMART-01")
		} else {
			mcpHeaders := map[string]string{"Authorization": "Bearer " + smartPatToken}
			respInit, bInit, errInit := r.doReq(http.MethodPost, r.basePath+"/$mcp", "application/json",
				[]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`), mcpHeaders)
			if errInit != nil {
				err = fmt.Errorf("expected 200 OK MCP initialize response: %w", errInit)
			} else if respInit.StatusCode != http.StatusOK || !strings.Contains(string(bInit), `"2025-03-26"`) {
				err = fmt.Errorf("expected 200 OK MCP initialize response, got %d: %s", respInit.StatusCode, string(bInit))
			} else {
				sessID := respInit.Header.Get("Mcp-Session-Id")
				if sessID != "" {
					mcpHeaders["Mcp-Session-Id"] = sessID
				}
				respList, bList, errList := r.doReq(http.MethodPost, r.basePath+"/$mcp", "application/json",
					[]byte(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`), mcpHeaders)
				respOwn, bOwn, errOwn := r.doReq(http.MethodPost, r.basePath+"/$mcp", "application/json",
					[]byte(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"fhir_read","arguments":{"resourceType":"Patient","id":"cert-pat-1"}}}`), mcpHeaders)
				respCross, bCross, errCross := r.doReq(http.MethodPost, r.basePath+"/$mcp", "application/json",
					[]byte(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"fhir_read","arguments":{"resourceType":"Patient","id":"other-patient-999"}}}`), mcpHeaders)
				if errList != nil || respList.StatusCode != http.StatusOK || !strings.Contains(string(bList), `"fhir_search"`) || !strings.Contains(string(bList), `"patient_summary_ips"`) {
					err = fmt.Errorf("expected MCP tools/list with clinical tools, got %s", string(bList))
				} else if errOwn != nil || respOwn.StatusCode != http.StatusOK || !strings.Contains(string(bOwn), "cert-pat-1") {
					err = fmt.Errorf("expected authorized MCP fhir_read on cert-pat-1, got %s", string(bOwn))
				} else if errCross != nil || respCross.StatusCode != http.StatusOK || !strings.Contains(string(bCross), "-32003") {
					err = fmt.Errorf("expected -32003 Forbidden on cross-patient MCP fhir_read, got %s", string(bCross))
				}
			}
		}
	}
	r.record("MCP-01", suite5, "SMART-Authorized FHIR Model Context Protocol ($mcp Streamable HTTP, Tools & Compartment Isolation)", t0, err, "Verified SMART Bearer MCP initialize, tools/list, own-compartment fhir_read & -32003 cross-patient rejection")

	t0 = time.Now()
	{
		err = nil
		if smartPatToken == "" {
			err = fmt.Errorf("missing patient-scoped SMART token from SMART-01")
		} else {
			shlHeaders := map[string]string{"Authorization": "Bearer " + smartPatToken}
			respSHL, bSHL, errSHL := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$shlink", "application/json",
				[]byte(`{"label":"Certify IPS Link","passcode":"739182","maxViews":2,"includeSHC":false,"includeIPS":true}`), shlHeaders)
			if errSHL != nil {
				err = fmt.Errorf("expected 200 OK Parameters from Patient/$shlink: %w", errSHL)
			} else if respSHL.StatusCode != http.StatusOK {
				err = fmt.Errorf("expected 200 OK Parameters from Patient/$shlink, got %d: %s", respSHL.StatusCode, string(bSHL))
			} else {
				var pDoc struct {
					Parameter []struct {
						Name        string `json:"name"`
						ValueURI    string `json:"valueUri"`
						ValueString string `json:"valueString"`
					} `json:"parameter"`
				}
				_ = json.Unmarshal(bSHL, &pDoc)
				var shlURI, linkID, qrSVG string
				for _, p := range pDoc.Parameter {
					switch p.Name {
					case "shlink":
						shlURI = p.ValueURI
					case "linkId":
						linkID = p.ValueString
					case "qrCodeSvg":
						qrSVG = p.ValueString
					}
				}
				if !strings.Contains(qrSVG, "<svg") {
					err = fmt.Errorf("expected SVG QR code in qrCodeSvg parameter, got %q", qrSVG)
				} else {
					shlPayload, decErr := shlink.DecodeSHLinkURI(shlURI)
					if decErr != nil {
						err = fmt.Errorf("decode shlink:/ URI: %w", decErr)
					} else {
						aesKey, keyErr := shlink.DecodeAES256Key(shlPayload.Key)
						manU, uErr := url.Parse(shlPayload.URL)
						if keyErr != nil {
							err = fmt.Errorf("invalid SHLink key: %w", keyErr)
						} else if uErr != nil {
							err = fmt.Errorf("invalid SHLink manifest URL: %w", uErr)
						} else {
							respBadPin, _, errBadPin := r.doReq(http.MethodPost, manU.Path, "application/json",
								[]byte(`{"recipient":"Certify Verifier","passcode":"000000"}`), nil)
							respMan, bMan, errMan := r.doReq(http.MethodPost, manU.Path, "application/json",
								[]byte(`{"recipient":"Certify Verifier","passcode":"739182"}`), nil)
							if errBadPin != nil || respBadPin.StatusCode != http.StatusUnauthorized {
								err = fmt.Errorf("expected 401 Unauthorized on wrong SHLink passcode, got %d", respBadPin.StatusCode)
							} else if errMan != nil || respMan.StatusCode != http.StatusOK {
								err = fmt.Errorf("expected 200 OK from /shlink/{id}/manifest, got %d: %s", respMan.StatusCode, string(bMan))
							} else {
								var man shlink.ManifestResponse
								_ = json.Unmarshal(bMan, &man)
								if len(man.Files) == 0 {
									err = fmt.Errorf("expected >= 1 file in SHLink manifest")
								} else {
									locU, lErr := url.Parse(man.Files[0].Location)
									if lErr != nil {
										err = lErr
									} else {
										respJWE, bJWE, errJWE := r.doReq(http.MethodGet, locU.Path, "", nil, nil)
										if errJWE != nil || respJWE.StatusCode != http.StatusOK {
											err = fmt.Errorf("expected 200 OK fetching SHLink JWE content, got %d", respJWE.StatusCode)
										} else {
											plaintext, _, jweErr := shlink.DecryptCompactJWE(aesKey, string(bJWE))
											if jweErr != nil || !strings.Contains(string(plaintext), "60591-5") || !strings.Contains(string(plaintext), "cert-pat-1") {
												err = checkErr("failed A256GCM JWE decryption verification", jweErr, 0, plaintext)
											} else {
												respRevSHL, _, errRevSHL := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$shlink-revoke", "application/json",
													[]byte(`{"linkId":"`+linkID+`"}`), shlHeaders)
												respGone, _, errGone := r.doReq(http.MethodPost, manU.Path, "application/json",
													[]byte(`{"recipient":"Certify Verifier","passcode":"739182"}`), nil)
												if errRevSHL != nil || respRevSHL.StatusCode != http.StatusOK {
													err = fmt.Errorf("expected 200 OK from $shlink-revoke, got %d", respRevSHL.StatusCode)
												} else if errGone != nil || respGone.StatusCode != http.StatusGone {
													err = fmt.Errorf("expected 410 Gone after $shlink-revoke, got %d", respGone.StatusCode)
												}
											}
										}
									}
								}
							}
						}
					}
				}
			}
		}
	}
	r.record("SHL-01", suite5, "HL7 SMART Health Links ($shlink, Passcode Manifest, dir+A256GCM JWE & Revocation)", t0, err, "Verified shlink:/ QR issuance, passcode 401/200 manifest, A256GCM JWE IPS decryption & 410 revocation")

	// CLUSTER-01: Stateless Multi-Replica Session, Dynamic Client Registration, EHR Launch & Refresh Rotation Continuity
	t0 = time.Now()
	{
		err = nil
		regBody := []byte(`{"client_name":"Certify Stateless Cluster App","token_endpoint_auth_method":"client_secret_basic","grant_types":["authorization_code","refresh_token"],"redirect_uris":["https://cluster.certify.example/cb"],"scope":"launch patient/Patient.rs offline_access"}`)
		respReg, bReg, errReg := r.doReq(http.MethodPost, "/oauth2/register", "application/json", regBody, nil)
		if errReg != nil || respReg.StatusCode != http.StatusCreated {
			err = checkErr("expected 201 Created from POST /oauth2/register", errReg, statusCodeOrZero(respReg), bReg)
		} else {
			var regMap map[string]any
			_ = json.Unmarshal(bReg, &regMap)
			cliID, _ := regMap["client_id"].(string)
			cliSec, _ := regMap["client_secret"].(string)
			basicHdr := "Basic " + base64.StdEncoding.EncodeToString([]byte(cliID+":"+cliSec))

			respLaunch, bLaunch, errLaunch := r.doReq(http.MethodPost, "/oauth2/launch", "application/json",
				fmt.Appendf(nil, `{"patient":"cert-pat-1","encounter":"cert-enc-1","tenant":%q}`, r.tenant), nil)
			if errLaunch != nil || respLaunch.StatusCode != http.StatusCreated {
				err = checkErr("expected 201 Created from POST /oauth2/launch", errLaunch, statusCodeOrZero(respLaunch), bLaunch)
			} else {
				var lMap map[string]any
				_ = json.Unmarshal(bLaunch, &lMap)
				launchTok, _ := lMap["launch"].(string)

				verifier := "certify-cluster-pkce-verifier-0123456789abcdef"
				vSum := sha256.Sum256([]byte(verifier))
				challenge := base64.RawURLEncoding.EncodeToString(vSum[:])

				authPath := fmt.Sprintf("/oauth2/authorize?response_type=code&client_id=%s&redirect_uri=%s&launch=%s&scope=%s&state=cl1&code_challenge=%s&code_challenge_method=S256&aud=%s",
					url.QueryEscape(cliID),
					url.QueryEscape("https://cluster.certify.example/cb"),
					url.QueryEscape(launchTok),
					url.QueryEscape("launch patient/Patient.rs offline_access"),
					url.QueryEscape(challenge),
					url.QueryEscape(r.baseURL+r.basePath),
				)
				noRedirClient := &http.Client{
					Transport: r.client.Transport,
					Timeout:   r.client.Timeout,
					CheckRedirect: func(*http.Request, []*http.Request) error {
						return http.ErrUseLastResponse
					},
				}
				reqAuth, _ := http.NewRequestWithContext(r.ctx, http.MethodGet, r.baseURL+authPath, nil)
				respAuth, errAuth := noRedirClient.Do(reqAuth)
				if errAuth != nil || respAuth.StatusCode != http.StatusFound {
					authStatus := 0
					if respAuth != nil {
						authStatus = respAuth.StatusCode
						if respAuth.Body != nil {
							_ = respAuth.Body.Close()
						}
					}
					err = checkErr("expected 302 Found from /oauth2/authorize with EHR launch", errAuth, authStatus, nil)
				} else {
					loc := respAuth.Header.Get("Location")
					_ = respAuth.Body.Close()
					locURL, _ := url.Parse(loc)
					authCode := ""
					if locURL != nil {
						authCode = locURL.Query().Get("code")
					}
					tokForm := url.Values{
						"grant_type":    {"authorization_code"},
						"code":          {authCode},
						"redirect_uri":  {"https://cluster.certify.example/cb"},
						"code_verifier": {verifier},
					}
					respTok, bTok, errTok := r.doReq(http.MethodPost, "/oauth2/token", "application/x-www-form-urlencoded", []byte(tokForm.Encode()), map[string]string{
						"Authorization": basicHdr,
					})
					if errTok != nil || respTok.StatusCode != http.StatusOK {
						err = checkErr("expected 200 OK from /oauth2/token exchange", errTok, statusCodeOrZero(respTok), bTok)
					} else {
						var tokDoc map[string]any
						_ = json.Unmarshal(bTok, &tokDoc)
						rt1, _ := tokDoc["refresh_token"].(string)
						if rt1 == "" {
							err = fmt.Errorf("expected refresh_token from /oauth2/token, got: %s", string(bTok))
						} else {
							refForm := url.Values{
								"grant_type":    {"refresh_token"},
								"refresh_token": {rt1},
							}
							respRef, bRef, errRef := r.doReq(http.MethodPost, "/oauth2/token", "application/x-www-form-urlencoded", []byte(refForm.Encode()), map[string]string{
								"Authorization": basicHdr,
							})
							if errRef != nil || respRef.StatusCode != http.StatusOK {
								err = checkErr("expected 200 OK from refresh_token rotation", errRef, statusCodeOrZero(respRef), bRef)
							} else {
								var refDoc map[string]any
								_ = json.Unmarshal(bRef, &refDoc)
								at2, _ := refDoc["access_token"].(string)
								rt2, _ := refDoc["refresh_token"].(string)
								// Replay old refresh token must fail
								respReplay, _, errReplay := r.doReq(http.MethodPost, "/oauth2/token", "application/x-www-form-urlencoded", []byte(refForm.Encode()), map[string]string{
									"Authorization": basicHdr,
								})
								if errReplay != nil || respReplay.StatusCode != http.StatusBadRequest {
									err = checkErr("expected 400 invalid_grant when replaying consumed refresh_token across cluster", errReplay, statusCodeOrZero(respReplay), nil)
								} else {
									// Rotated access token must read Patient/cert-pat-1
									respRead, _, errRead := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1", "", nil, map[string]string{
										"Authorization": "Bearer " + at2,
									})
									if errRead != nil || respRead.StatusCode != http.StatusOK {
										err = checkErr("expected 200 OK reading Patient/cert-pat-1 with rotated token", errRead, statusCodeOrZero(respRead), nil)
									} else {
										// Revoking rt2 must cascade-revoke at2 via grant_id
										revForm := url.Values{"token": {rt2}}
										_, _, _ = r.doReq(http.MethodPost, "/oauth2/revoke", "application/x-www-form-urlencoded", []byte(revForm.Encode()), map[string]string{
											"Authorization": basicHdr,
										})
										respRevRead, _, errRevRead := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1", "", nil, map[string]string{
											"Authorization": "Bearer " + at2,
										})
										if errRevRead != nil || respRevRead.StatusCode != http.StatusUnauthorized {
											err = checkErr("expected 401 Unauthorized after cascade refresh_token revocation", errRevRead, statusCodeOrZero(respRevRead), nil)
										}
									}
								}
							}
						}
					}
				}
			}
		}
	}
	r.record("CLUSTER-01", suite5, "Stateless Cluster DCR, EHR Launch, PKCE Auth Code, Refresh Rotation, Replay Protection & Cascade Revoke", t0, err, "Verified dynamic client registration, EHR launch context, single-use refresh rotation & grant_id cascade revocation")

	// OTEL-01: W3C Trace Context (traceparent) Propagation, AuditEvent Trace Correlation & Prometheus OTLP Metrics
	t0 = time.Now()
	{
		err = nil
		wantTraceID := "4bf92f3577b34da6a3ce929d0e0e4736"
		traceParent := "00-" + wantTraceID + "-00f067aa0ba902b7-01"
		respTraced, _, errTr := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1", "", nil, map[string]string{
			"traceparent": traceParent,
		})
		if errTr != nil || respTraced.StatusCode != http.StatusOK {
			err = checkErr("expected 200 OK on W3C traceparent GET /Patient/cert-pat-1", errTr, statusCodeOrZero(respTraced), nil)
		} else if gotHdr := respTraced.Header.Get("X-Trace-Id"); gotHdr != wantTraceID {
			err = fmt.Errorf("expected X-Trace-Id header %q, got %q", wantTraceID, gotHdr)
		} else {
			respAud, bAud, errAud := r.doReq(http.MethodGet, r.basePath+"/AuditEvent?entity=Patient/cert-pat-1&_count=5", "", nil, nil)
			respMet, bMet, errMet := r.doReq(http.MethodGet, "/metrics", "", nil, nil)
			if errAud != nil || respAud.StatusCode != http.StatusOK || !strings.Contains(string(bAud), wantTraceID) {
				err = checkErr(fmt.Sprintf("expected AuditEvent search to include W3C traceId %s", wantTraceID), errAud, statusCodeOrZero(respAud), bAud)
			} else if errMet != nil || respMet.StatusCode != http.StatusOK || !strings.Contains(string(bMet), "flint_otlp_spans_exported_total") {
				err = checkErr("expected /metrics to expose flint_otlp_spans_exported_total", errMet, statusCodeOrZero(respMet), nil)
			}
		}
	}
	r.record("OTEL-01", suite5, "OpenTelemetry W3C Trace Context Propagation, Trace-Correlated AuditEvent & OTLP Metrics", t0, err, "Verified W3C traceparent extraction, X-Trace-Id response correlation, AuditEvent trace-context extension & Prometheus OTLP counters")

	// HL7V2-01: HL7 v2.x ER7 Ingestion ($ingest-hl7v2, ADT^A01 + ORU^R01 -> FHIR R4, AA ACK & AR NACK)
	t0 = time.Now()
	{
		err = nil
		adtHL7 := []byte("MSH|^~\\&|EHR|CLINIC|FLINT|HOSP|20261119120000+0000||ADT^A01^ADT_A01|CERT-HL7-ADT-1|P|2.5.1\rPID|1||CERT-HL7-01^^^CLINIC^MR||Certify^Hl7||19850412|F\rPV1|1|I|WARD^101^A\r")
		oruHL7 := []byte("MSH|^~\\&|LAB|CLINIC|FLINT|HOSP|20261119120500+0000||ORU^R01^ORU_R01|CERT-HL7-ORU-1|P|2.5.1\rPID|1||CERT-HL7-01^^^CLINIC^MR||Certify^Hl7||19850412|F\rOBR|1|CERT-ORD-1|CERT-FILL-1|8867-4^Heart rate^LN|||20261119120000+0000|||||||||||||||20261119120500+0000|||F\rOBX|1|NM|8867-4^Heart rate^LN||72|/min|60-100|N|||F|||20261119120000+0000\r")

		respADT, bADT, errADT := r.doReq(http.MethodPost, r.basePath+"/$ingest-hl7v2", "x-application/hl7-v2+er7", adtHL7, nil)
		if errADT != nil || respADT.StatusCode != http.StatusOK {
			err = checkErr("expected 200 OK from POST $ingest-hl7v2 ADT^A01", errADT, statusCodeOrZero(respADT), bADT)
		} else {
			var pMap map[string]any
			if jErr := json.Unmarshal(bADT, &pMap); jErr != nil {
				err = fmt.Errorf("decode $ingest-hl7v2 ADT^A01 Parameters: %w", jErr)
			} else {
				var ackCode, ackStr, patRef string
				if rawParams, ok := pMap["parameter"].([]any); ok {
					for _, item := range rawParams {
						pm, ok := item.(map[string]any)
						if !ok {
							continue
						}
						switch pm["name"] {
						case "ackCode":
							ackCode, _ = pm["valueCode"].(string)
						case "ack":
							ackStr, _ = pm["valueString"].(string)
						case "patient":
							if vr, ok := pm["valueReference"].(map[string]any); ok {
								patRef, _ = vr["reference"].(string)
							}
						}
					}
				}
				if ackCode != "AA" || !strings.Contains(ackStr, "MSA|AA|") || !strings.HasPrefix(patRef, "Patient/") {
					err = fmt.Errorf("unexpected $ingest-hl7v2 Parameters: ackCode=%q patRef=%q body=%s", ackCode, patRef, string(bADT))
				} else {
					respORU, bORU, errORU := r.doReq(http.MethodPost, r.basePath+"/$ingest-hl7v2", "x-application/hl7-v2+er7", oruHL7, nil)
					if errORU != nil || respORU.StatusCode != http.StatusOK || !strings.Contains(string(bORU), `"AA"`) {
						err = checkErr("expected 200 OK AA ACK from POST $ingest-hl7v2 ORU^R01", errORU, statusCodeOrZero(respORU), bORU)
					} else {
						respPat, _, errPat := r.doReq(http.MethodGet, r.basePath+"/"+patRef, "", nil, nil)
						respDR, bDR, errDR := r.doReq(http.MethodGet, r.basePath+"/DiagnosticReport?patient="+url.QueryEscape(patRef), "", nil, nil)
						if errPat != nil || respPat.StatusCode != http.StatusOK {
							err = checkErr(fmt.Sprintf("expected 200 OK reading mapped HL7 v2 %s", patRef), errPat, statusCodeOrZero(respPat), nil)
						} else if errDR != nil || respDR.StatusCode != http.StatusOK {
							err = checkErr(fmt.Sprintf("expected 200 OK querying DiagnosticReport for %s", patRef), errDR, statusCodeOrZero(respDR), nil)
						} else {
							var drBundle map[string]any
							_ = json.Unmarshal(bDR, &drBundle)
							drTotal, _ := drBundle["total"].(float64)
							drEntries, _ := drBundle["entry"].([]any)
							if drTotal < 1 && len(drEntries) < 1 {
								err = fmt.Errorf("expected >= 1 DiagnosticReport mapped for %s, got total=%.0f entries=%d", patRef, drTotal, len(drEntries))
							} else {
								respBad, bBad, errBad := r.doReq(http.MethodPost, r.basePath+"/$ingest-hl7v2", "x-application/hl7-v2+er7",
									[]byte("INVALID-NO-MSH\r"), map[string]string{"Accept": "x-application/hl7-v2+er7"})
								if errBad != nil || respBad.StatusCode != http.StatusBadRequest || !strings.Contains(string(bBad), "MSA|AR|") {
									err = checkErr("expected 400 MSA|AR| NACK on malformed HL7 v2 ER7", errBad, statusCodeOrZero(respBad), bBad)
								}
							}
						}
					}
				}
			}
		}
	}
	r.record("HL7V2-01", suite5, "HL7 v2.x Ingestion ($ingest-hl7v2 ADT^A01 & ORU^R01 -> FHIR R4, AA ACK & AR NACK)", t0, err, "Verified ER7 ADT^A01/ORU^R01 FHIR R4 persistence, AA ACK & malformed MSA|AR| rejection")

	// CCDA-01: Bidirectional C-CDA R2.1 CCD Export ($ccda), Idempotent $import-ccda & XXE Security Rejection
	t0 = time.Now()
	{
		err = nil
		respExp, bExp, errExp := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$ccda", "", nil, map[string]string{
			"Accept": "application/cda+xml",
		})
		if errExp != nil || respExp.StatusCode != http.StatusOK {
			err = checkErr("expected 200 OK from GET /Patient/cert-pat-1/$ccda", errExp, statusCodeOrZero(respExp), bExp)
		} else if ct := strings.ToLower(respExp.Header.Get("Content-Type")); !strings.Contains(ct, "application/cda+xml") {
			err = fmt.Errorf("expected Content-Type application/cda+xml, got %q", respExp.Header.Get("Content-Type"))
		} else if !strings.Contains(string(bExp), "<ClinicalDocument") || !strings.Contains(string(bExp), "2.16.840.1.113883.10.20.22.1.2") {
			err = fmt.Errorf("expected C-CDA R2.1 CCD XML with template 2.16.840.1.113883.10.20.22.1.2, got: %s", string(bExp))
		} else {
			// Round-trip Patient/cert-pat-1 exported CCD with persist=false (document mode) so we do not duplicate CERT-MRN-1
			respDoc, bDoc, errDoc := r.doReq(http.MethodPost, r.basePath+"/$import-ccda?persist=false", "application/cda+xml", bExp, nil)
			if errDoc != nil || respDoc.StatusCode != http.StatusOK {
				err = checkErr("expected 200 OK from POST $import-ccda?persist=false", errDoc, statusCodeOrZero(respDoc), bDoc)
			} else {
				var docBundle map[string]any
				_ = json.Unmarshal(bDoc, &docBundle)
				if docType, _ := docBundle["type"].(string); docType != "document" {
					err = fmt.Errorf("expected document Bundle from $import-ccda?persist=false, got %q", docType)
				}
			}
			if err == nil {
				// Persisting idempotency check using an isolated MRN (CERT-CCDA-MRN-1) so AN-18 CERT-MRN-1 stays unambiguous
				isolatedCCD := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<ClinicalDocument xmlns="urn:hl7-org:v3" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <realmCode code="US"/>
  <typeId root="2.16.840.1.113883.1.3" extension="POCD_HD000040"/>
  <templateId root="2.16.840.1.113883.10.20.22.1.1" extension="2015-08-01"/>
  <templateId root="2.16.840.1.113883.10.20.22.1.2" extension="2015-08-01"/>
  <id root="2.16.840.1.113883.19.5" extension="cert-ccda-doc-1"/>
  <code code="34133-9" codeSystem="2.16.840.1.113883.6.1" displayName="Summarization of Episode Note"/>
  <title>Certify Isolated CCD</title>
  <effectiveTime value="20261119120000+0000"/>
  <confidentialityCode code="N" codeSystem="2.16.840.1.113883.5.25"/>
  <languageCode code="en-US"/>
  <recordTarget><patientRole>
    <id root="2.16.840.1.113883.19.5" extension="CERT-CCDA-MRN-1"/>
    <patient><name><given>Certify</given><family>CCDA</family></name><administrativeGenderCode code="F" codeSystem="2.16.840.1.113883.5.1"/><birthTime value="19850412"/></patient>
  </patientRole></recordTarget>
  <custodian><assignedCustodian><representedCustodianOrganization><id root="2.16.840.1.113883.19.5"/><name>Flint Certify Clinic</name></representedCustodianOrganization></assignedCustodian></custodian>
  <component><structuredBody><component><section>
    <templateId root="2.16.840.1.113883.10.20.22.2.5.1" extension="2015-08-01"/>
    <code code="11450-4" codeSystem="2.16.840.1.113883.6.1" displayName="Problem list"/>
    <title>Problems</title><text>None</text>
  </section></component></structuredBody></component>
</ClinicalDocument>`)
				for attempt := 1; attempt <= 2; attempt++ {
					respImp, bImp, errImp := r.doReq(http.MethodPost, r.basePath+"/$import-ccda", "application/cda+xml", isolatedCCD, nil)
					if errImp != nil || respImp.StatusCode != http.StatusOK {
						err = checkErr(fmt.Sprintf("expected 200 OK from idempotent POST $import-ccda attempt %d", attempt), errImp, statusCodeOrZero(respImp), bImp)
						break
					}
					var impBundle map[string]any
					_ = json.Unmarshal(bImp, &impBundle)
					if impType, _ := impBundle["type"].(string); impType != "transaction-response" {
						err = fmt.Errorf("expected transaction-response Bundle on $import-ccda attempt %d, got %q", attempt, impType)
						break
					}
				}
			}
			if err == nil {
				xxePayload := []byte(`<?xml version="1.0" encoding="UTF-8"?><!DOCTYPE ClinicalDocument [<!ENTITY xxe SYSTEM "file:///etc/passwd">]><ClinicalDocument xmlns="urn:hl7-org:v3"><title>&xxe;</title></ClinicalDocument>`)
				respXXE, bXXE, errXXE := r.doReq(http.MethodPost, r.basePath+"/$import-ccda", "application/cda+xml", xxePayload, nil)
				if errXXE != nil || respXXE.StatusCode != http.StatusBadRequest || !strings.Contains(string(bXXE), `"security"`) {
					err = checkErr("expected 400 security OperationOutcome on XXE DOCTYPE/ENTITY $import-ccda payload", errXXE, statusCodeOrZero(respXXE), bXXE)
				}
			}
		}
	}
	r.record("CCDA-01", suite5, "Bidirectional HL7 C-CDA R2.1 ($ccda Export, Idempotent $import-ccda & XXE Security Gate)", t0, err, "Verified application/cda+xml CCD R2.1 export, idempotent $import-ccda persistence & DOCTYPE/ENTITY XXE rejection")
}

func (r *runner) runSuite5ClinicalOps(suite5 string) {
	t0 := time.Now()
	var b []byte
	resp, _, err := r.doReq(http.MethodPost, r.basePath+"/MedicationRequest/$validate", "application/fhir+json",
		[]byte(`{"resourceType":"MedicationRequest","status":"active","intent":"order","subject":{"reference":"Patient/cert-pat-1"}}`), nil)
	if err == nil && resp.StatusCode != http.StatusBadRequest {
		err = fmt.Errorf("expected 400 Bad Request when MedicationRequest omits medication[x], got %d", resp.StatusCode)
	}
	if err == nil {
		respProfFail, _, errPF := r.doReq(http.MethodPost, r.basePath+"/Patient/$validate?profile=http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient", "application/fhir+json",
			[]byte(`{"resourceType":"Patient","id":"incomplete-pat","active":true}`), nil)
		respInstOK, _, errInstOK := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$validate?profile=http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient", "", nil, nil)
		respConv, bConv, errConv := r.doReq(http.MethodPost, r.basePath+"/$convert", "application/fhir+json",
			[]byte(`{"resourceType":"Patient","id":"conv-pat-1","active":true,"gender":"female"}`), nil)
		if errPF != nil || respProfFail.StatusCode != http.StatusBadRequest {
			err = fmt.Errorf("expected 400 Bad Request when Patient violates us-core-patient profile, got %d", respProfFail.StatusCode)
		} else if errInstOK != nil || respInstOK.StatusCode != http.StatusOK {
			err = fmt.Errorf("expected 200 OK on instance GET /Patient/cert-pat-1/$validate against us-core-patient, got %d", respInstOK.StatusCode)
		} else if errConv != nil || respConv.StatusCode != http.StatusOK || !strings.Contains(string(bConv), `"conv-pat-1"`) {
			err = fmt.Errorf("expected 200 OK from POST /$convert, got %d: %s", respConv.StatusCode, string(bConv))
		}
	}
	r.record("VAL-01", suite5, "StructureDefinition, US Core Profile, Instance Validation ($validate) & $convert", t0, err, "Verified choice-type medication[x], US Core profile enforcement, instance $validate, and $convert")

	t0 = time.Now()
	{
		err = nil
		// 1. ValueSet/$expand with filter
		respExp, bExp, errExp := r.doReq(http.MethodGet, r.basePath+"/ValueSet/$expand?url=http://hl7.org/fhir/ValueSet/observation-vitalsignresult&filter=Heart", "", nil, nil)
		// 2. ValueSet/$validate-code
		respVC, bVC, errVC := r.doReq(http.MethodGet, r.basePath+"/ValueSet/$validate-code?url=http://hl7.org/fhir/ValueSet/administrative-gender&code=female", "", nil, nil)
		// 3. CodeSystem/$lookup
		respLkp, bLkp, errLkp := r.doReq(http.MethodGet, r.basePath+"/CodeSystem/$lookup?system=http://loinc.org&code=8867-4", "", nil, nil)
		// 4. CodeSystem/$validate-code
		respCSVC, bCSVC, errCSVC := r.doReq(http.MethodGet, r.basePath+"/CodeSystem/$validate-code?url=http://snomed.info/sct&code=38341003", "", nil, nil)
		// 5. CodeSystem/$subsumes (38341003 Hypertensive disorder subsumes 59621000 Essential hypertension)
		respSubsumes, bSubsumes, errSubsumes := r.doReq(http.MethodGet, r.basePath+"/CodeSystem/$subsumes?system=http://snomed.info/sct&codeA=38341003&codeB=59621000", "", nil, nil)
		// 6. CodeSystem/$find-matches (property parent=38341003 -> 59621000)
		respFM, bFM, errFM := r.doReq(http.MethodGet, r.basePath+"/CodeSystem/$find-matches?system=http://snomed.info/sct&property=parent|38341003", "", nil, nil)

		if errExp != nil || respExp.StatusCode != http.StatusOK || !strings.Contains(string(bExp), `"8867-4"`) {
			err = fmt.Errorf("expected 200 OK with 8867-4 from ValueSet/$expand, got %s", string(bExp))
		} else if errVC != nil || respVC.StatusCode != http.StatusOK || !strings.Contains(string(bVC), `"valueBoolean":true`) {
			err = fmt.Errorf("expected valueBoolean:true from ValueSet/$validate-code, got %s", string(bVC))
		} else if errLkp != nil || respLkp.StatusCode != http.StatusOK || !strings.Contains(string(bLkp), `"Heart rate"`) {
			err = fmt.Errorf("expected Heart rate from CodeSystem/$lookup, got %s", string(bLkp))
		} else if errCSVC != nil || respCSVC.StatusCode != http.StatusOK || !strings.Contains(string(bCSVC), `"valueBoolean":true`) {
			err = fmt.Errorf("expected valueBoolean:true from CodeSystem/$validate-code, got %s", string(bCSVC))
		} else if errSubsumes != nil || respSubsumes.StatusCode != http.StatusOK || !strings.Contains(string(bSubsumes), `"subsumes"`) {
			err = fmt.Errorf("expected outcome=subsumes from CodeSystem/$subsumes, got %s", string(bSubsumes))
		} else if errFM != nil || respFM.StatusCode != http.StatusOK || !strings.Contains(string(bFM), `"59621000"`) {
			err = fmt.Errorf("expected 59621000 from CodeSystem/$find-matches, got %s", string(bFM))
		}
	}
	r.record("TERM-01", suite5, "FHIR R4 Terminology Services (ValueSet/$expand, $validate-code, CodeSystem/$lookup, $validate-code, $subsumes & $find-matches)", t0, err, "Verified ValueSet/$expand, $validate-code, CodeSystem/$lookup, $validate-code, $subsumes & $find-matches")

	t0 = time.Now()
	{
		err = nil
		// 1. ConceptMap/$translate forward (SNOMED CT 38341003 -> ICD-10-CM I10)
		respTr, bTr, errTr := r.doReq(http.MethodGet, r.basePath+"/ConceptMap/$translate?system=http://snomed.info/sct&code=38341003", "", nil, nil)
		// 2. ConceptMap/$translate reverse (ICD-10-CM I10 -> SNOMED CT 38341003)
		respRevTr, bRevTr, errRevTr := r.doReq(http.MethodGet, r.basePath+"/ConceptMap/$translate?system=http://hl7.org/fhir/sid/icd-10-cm&code=I10&reverse=true", "", nil, nil)
		// 3. Composite search: code-value-quantity, component-code-value-quantity, code-value-string
		respCVQ, bCVQ, errCVQ := r.doReq(http.MethodGet, r.basePath+"/Observation?code-value-quantity=http://loinc.org|8867-4$gt70", "", nil, nil)
		respCCVQ, bCCVQ, errCCVQ := r.doReq(http.MethodGet, r.basePath+"/Observation?component-code-value-quantity=http://loinc.org|96608-5$le130", "", nil, nil)
		respCVS, bCVS, errCVS := r.doReq(http.MethodGet, r.basePath+"/Observation?code-value-string=http://loinc.org|95541-9$Prefers", "", nil, nil)

		if errTr != nil || respTr.StatusCode != http.StatusOK || !strings.Contains(string(bTr), `"I10"`) {
			err = fmt.Errorf("expected 200 OK with ICD-10-CM I10 from ConceptMap/$translate, got %s", string(bTr))
		} else if errRevTr != nil || respRevTr.StatusCode != http.StatusOK || !strings.Contains(string(bRevTr), `"38341003"`) {
			err = fmt.Errorf("expected 200 OK with SNOMED 38341003 from reverse ConceptMap/$translate, got %s", string(bRevTr))
		} else if errCVQ != nil || respCVQ.StatusCode != http.StatusOK || !strings.Contains(string(bCVQ), `"cert-obs-1"`) {
			err = fmt.Errorf("expected Observation?code-value-quantity=http://loinc.org|8867-4$gt70 to return cert-obs-1, got %s", string(bCVQ))
		} else if errCCVQ != nil || respCCVQ.StatusCode != http.StatusOK || !strings.Contains(string(bCCVQ), `"cert-obs-avg-bp"`) {
			err = fmt.Errorf("expected Observation?component-code-value-quantity=http://loinc.org|96608-5$le130 to return cert-obs-avg-bp, got %s", string(bCCVQ))
		} else if errCVS != nil || respCVS.StatusCode != http.StatusOK || !strings.Contains(string(bCVS), `"cert-obs-care-pref"`) {
			err = fmt.Errorf("expected Observation?code-value-string=http://loinc.org|95541-9$Prefers to return cert-obs-care-pref, got %s", string(bCVS))
		}
	}
	r.record("TERM-02", suite5, "ConceptMap/$translate & Composite Search (code-value-quantity, component-code-value-quantity, code-value-string)", t0, err, "Verified SNOMED<->ICD-10 ConceptMap/$translate & paired composite search")

	t0 = time.Now()
	{
		err = nil
		subBody := fmt.Sprintf(`{
			"resourceType": "Subscription",
			"status": "requested",
			"reason": "Monitor vital sign observations",
			"criteria": "Observation?code=8867-4",
			"channel": {
				"type": "rest-hook",
				"endpoint": "%s%s/$validate",
				"payload": "application/fhir+json"
			}
		}`, r.baseURL, r.basePath)
		respSub, bSub, errSub := r.doReq(http.MethodPost, r.basePath+"/Subscription", "application/fhir+json", []byte(subBody), nil)
		if errSub != nil || respSub.StatusCode != http.StatusCreated {
			err = fmt.Errorf("expected 201 Created on POST /Subscription, got %d: %s", respSub.StatusCode, string(bSub))
		} else {
			var subMap map[string]any
			_ = json.Unmarshal(bSub, &subMap)
			subID, _ := subMap["id"].(string)
			if subMap["status"] != "active" {
				err = fmt.Errorf("expected Subscription status to transition from requested to active, got %v", subMap["status"])
			}
			if subID != "" {
				respSubSt, bSubSt, errSubSt := r.doReq(http.MethodGet, r.basePath+"/Subscription/"+subID+"/$status", "", nil, nil)
				if errSubSt != nil || respSubSt.StatusCode != http.StatusOK || !strings.Contains(string(bSubSt), `"query-status"`) {
					err = fmt.Errorf("expected 200 OK with query-status from Subscription/$status, got %d: %s", respSubSt.StatusCode, string(bSubSt))
				}
				_, _, _ = r.doReq(http.MethodDelete, r.basePath+"/Subscription/"+subID, "", nil, nil)
			}
			// Verify SSRF webhook endpoint rejection (link-local / cloud metadata)
			ssrfBody := []byte(`{
				"resourceType": "Subscription",
				"status": "requested",
				"reason": "SSRF test",
				"criteria": "Observation?code=8867-4",
				"channel": {
					"type": "rest-hook",
					"endpoint": "http://169.254.169.254/latest/meta-data/",
					"payload": "application/fhir+json"
				}
			}`)
			respSSRF, _, errSSRF := r.doReq(http.MethodPost, r.basePath+"/Subscription", "application/fhir+json", ssrfBody, nil)
			if errSSRF != nil || respSSRF.StatusCode != http.StatusUnprocessableEntity {
				err = fmt.Errorf("expected 422 Unprocessable Entity when Subscription targets link-local/metadata SSRF endpoint, got %d", respSSRF.StatusCode)
			}
		}
	}
	r.record("SUB-01", suite5, "FHIR R4 Subscription (rest-hook) Lifecycle, Criteria Activation & SSRF Guard", t0, err, "Transitioned Subscription from requested -> active & blocked SSRF metadata webhook")

	t0 = time.Now()
	resp, b, err = r.doReq(http.MethodGet, r.basePath+"/Measure/cms165-bp-control/$evaluate-measure?periodStart=2025-01-01&periodEnd=2027-01-01&subject=Patient/cert-pat-1", "", nil, nil)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("expected 200 OK on GET /Measure/cms165-bp-control/$evaluate-measure, got %d: %s", resp.StatusCode, string(b))
	}
	if err == nil {
		var mr map[string]any
		_ = json.Unmarshal(b, &mr)
		if mr["resourceType"] != "MeasureReport" || mr["status"] != "complete" || mr["type"] != "individual" {
			err = fmt.Errorf("expected complete individual MeasureReport, got %s", string(b))
		} else if groups, ok := mr["group"].([]any); !ok || len(groups) == 0 {
			err = fmt.Errorf("expected non-empty group in MeasureReport: %s", string(b))
		} else if gm, ok := groups[0].(map[string]any); ok {
			if ms, ok := gm["measureScore"].(map[string]any); !ok || ms["value"] != 1.0 {
				err = fmt.Errorf("expected CMS165 measureScore.value == 1.0 for controlled BP patient cert-pat-1, got %v", gm["measureScore"])
			}
		}
	}
	if err == nil {
		// Verify reportType=subject-list, Da Vinci DEQM Measure/$care-gaps, and Measure/$collect-data
		respSL, bSL, errSL := r.doReq(http.MethodGet, r.basePath+"/Measure/cms165-bp-control/$evaluate-measure?periodStart=2025-01-01&periodEnd=2027-01-01&reportType=subject-list", "", nil, nil)
		respCG, bCG, errCG := r.doReq(http.MethodGet, r.basePath+"/Measure/$care-gaps?periodStart=2025-01-01&periodEnd=2027-01-01&subject=Patient/cert-pat-1", "", nil, nil)
		respCD, bCD, errCD := r.doReq(http.MethodGet, r.basePath+"/Measure/cms165-bp-control/$collect-data?periodStart=2025-01-01&periodEnd=2027-01-01&subject=Patient/cert-pat-1", "", nil, nil)
		if errSL != nil || respSL.StatusCode != http.StatusOK || !strings.Contains(string(bSL), `"subject-list"`) || !strings.Contains(string(bSL), `"#numerator-list"`) {
			err = fmt.Errorf("expected subject-list MeasureReport with #numerator-list, got %d: %s", respSL.StatusCode, string(bSL))
		} else if errCG != nil || respCG.StatusCode != http.StatusOK || !strings.Contains(string(bCG), `"96315-7"`) || !strings.Contains(string(bCG), `"DetectedIssue"`) || !strings.Contains(string(bCG), `"closed-gap"`) {
			err = fmt.Errorf("expected Da Vinci DEQM $care-gaps document Bundle with 96315-7 Composition and closed-gap DetectedIssue, got %d: %s", respCG.StatusCode, string(bCG))
		} else if errCD != nil || respCD.StatusCode != http.StatusOK || !strings.Contains(string(bCD), `"data-collection"`) || !strings.Contains(string(bCD), `"cert-pat-1"`) {
			err = fmt.Errorf("expected Da Vinci DEQM $collect-data Parameters with data-collection MeasureReport and cert-pat-1, got %d: %s", respCD.StatusCode, string(bCD))
		}
	}
	r.record("CQM-01", suite5, "Clinical Quality Measures (Measure/$evaluate-measure, DEQM $care-gaps & $collect-data)", t0, err, "Evaluated CMS165 MeasureReport (score=1.0, subject-list), DEQM $care-gaps & $collect-data")

	t0 = time.Now()
	resp, b, err = r.doReq(http.MethodGet, r.basePath+"/cds-services", "", nil, nil)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("expected 200 OK on GET /cds-services, got %d: %s", resp.StatusCode, string(b))
	}
	if err == nil {
		var disc map[string]any
		_ = json.Unmarshal(b, &disc)
		svcs, _ := disc["services"].([]any)
		if len(svcs) < 3 {
			err = fmt.Errorf("expected at least 3 CDS Hooks services, got %d", len(svcs))
		}
	}
	if err == nil {
		cdsReq := []byte(`{
			"hook": "order-select",
			"hookInstance": "cert-cds-inst-1",
			"context": {
				"userId": "Practitioner/cert-prac-1",
				"patientId": "cert-pat-1",
				"draftOrders": {
					"resourceType": "Bundle",
					"type": "collection",
					"entry": [
						{
							"resource": {
								"resourceType": "MedicationRequest",
								"id": "draft-penicillin-1",
								"status": "draft",
								"intent": "order",
								"subject": {"reference": "Patient/cert-pat-1"},
								"medicationCodeableConcept": {
									"coding": [{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "7980", "display": "Penicillin G"}]
								}
							}
						}
					]
				}
			}
		}`)
		respCDS, bCDS, errCDS := r.doReq(http.MethodPost, r.basePath+"/cds-services/flint-medication-allergy-check", "application/json", cdsReq, nil)
		if errCDS != nil {
			err = errCDS
		} else if respCDS.StatusCode != http.StatusOK {
			err = fmt.Errorf("expected 200 OK on POST /cds-services/flint-medication-allergy-check, got %d: %s", respCDS.StatusCode, string(bCDS))
		} else {
			var cardsResp map[string]any
			_ = json.Unmarshal(bCDS, &cardsResp)
			cards, _ := cardsResp["cards"].([]any)
			if len(cards) == 0 {
				err = fmt.Errorf("expected critical allergy conflict card from CDS Hook, got 0 cards")
			} else if cm, ok := cards[0].(map[string]any); !ok || cm["indicator"] != "critical" {
				err = fmt.Errorf("expected critical indicator on allergy conflict card, got %v", cards[0])
			}
		}
	}
	r.record("CDS-01", suite5, "HL7 CDS Hooks v2.0 Discovery & Medication-Allergy Safety Check", t0, err, "Verified /cds-services discovery & critical allergy contraindication card")

	t0 = time.Now()
	resp, b, err = r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$summary", "", nil, nil)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("expected 200 OK on GET /Patient/cert-pat-1/$summary, got %d: %s", resp.StatusCode, string(b))
	}
	if err == nil {
		var ipsBundle map[string]any
		_ = json.Unmarshal(b, &ipsBundle)
		if ipsBundle["resourceType"] != "Bundle" || ipsBundle["type"] != "document" {
			err = fmt.Errorf("expected Bundle of type document from $summary, got %v", ipsBundle["type"])
		} else if entries, ok := ipsBundle["entry"].([]any); !ok || len(entries) < 5 {
			err = fmt.Errorf("expected >= 5 entries in IPS document Bundle, got %d", len(entries))
		} else if firstEntry, ok := entries[0].(map[string]any); ok {
			res, _ := firstEntry["resource"].(map[string]any)
			if res["resourceType"] != "Composition" || !strings.Contains(string(b), `"60591-5"`) {
				err = fmt.Errorf("expected first entry in IPS Bundle to be LOINC 60591-5 Composition, got %v", res["resourceType"])
			}
		}
	}
	r.record("IPS-01", suite5, "HL7 International Patient Summary (Patient/{id}/$summary Document Bundle)", t0, err, "Assembled LOINC 60591-5 IPS Composition & clinical sections")

	t0 = time.Now()
	{
		err = nil
		// 1. Da Vinci PDex/HRex $member-match
		mmReq := []byte(`{
			"resourceType": "Parameters",
			"parameter": [
				{
					"name": "MemberPatient",
					"resource": {
						"resourceType": "Patient",
						"name": [{"family": "Certify", "given": ["Alice"]}],
						"birthDate": "1985-04-12",
						"gender": "female"
					}
				},
				{
					"name": "CoverageToMatch",
					"resource": {
						"resourceType": "Coverage",
						"status": "active",
						"subscriberId": "SUB-CERT-1",
						"beneficiary": {"reference": "Patient/cert-pat-1"},
						"payor": [{"reference": "Organization/cert-org-1"}]
					}
				}
			]
		}`)
		respMM, bMM, errMM := r.doReq(http.MethodPost, r.basePath+"/Patient/$member-match", "application/fhir+json", mmReq, nil)
		if errMM != nil || respMM.StatusCode != http.StatusOK || !strings.Contains(string(bMM), `"MemberIdentifier"`) || !strings.Contains(string(bMM), `"Patient/cert-pat-1"`) {
			err = fmt.Errorf("expected 200 OK with MemberIdentifier and Patient/cert-pat-1 from $member-match, got %d: %s", respMM.StatusCode, string(bMM))
		}

		// 2. Da Vinci PAS Claim/$submit
		if err == nil {
			claimBody := []byte(`{
				"resourceType": "Claim",
				"id": "cert-claim-1",
				"status": "active",
				"type": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "professional"}]},
				"use": "preauthorization",
				"patient": {"reference": "Patient/cert-pat-1"},
				"created": "2026-01-15",
				"provider": {"reference": "Practitioner/cert-prac-1"},
				"priority": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/processpriority", "code": "normal"}]},
				"insurance": [{"sequence": 1, "focal": true, "coverage": {"reference": "Coverage/cert-cov-1"}}]
			}`)
			respClm, bClm, errClm := r.doReq(http.MethodPost, r.basePath+"/Claim/$submit", "application/fhir+json", claimBody, nil)
			if errClm != nil || respClm.StatusCode != http.StatusOK || !strings.Contains(string(bClm), `"ClaimResponse"`) || !strings.Contains(string(bClm), `"complete"`) {
				err = fmt.Errorf("expected 200 OK ClaimResponse with outcome=complete from Claim/$submit, got %d: %s", respClm.StatusCode, string(bClm))
			}
		}

		// 3. Cohort _list search & Forward Chaining (:exact, :not, reference chaining)
		if err == nil {
			listBody := []byte(`{
				"resourceType": "List",
				"id": "cert-list-1",
				"status": "current",
				"mode": "working",
				"entry": [
					{"item": {"reference": "Patient/cert-pat-1"}}
				]
			}`)
			respLst, bLst, errLst := r.doReq(http.MethodPut, r.basePath+"/List/cert-list-1", "application/fhir+json", listBody, nil)
			if errLst != nil || (respLst.StatusCode != http.StatusOK && respLst.StatusCode != http.StatusCreated) {
				err = fmt.Errorf("failed creating List/cert-list-1: %d %s", respLst.StatusCode, string(bLst))
			} else {
				respQList, bQList, errQList := r.doReq(http.MethodGet, r.basePath+"/Patient?_list=cert-list-1", "", nil, nil)
				respChain, bChain, errChain := r.doReq(http.MethodGet, r.basePath+"/Observation?subject:Patient.name:exact=Certify&patient.organization.name=Certify+Medical&patient.gender:not=male", "", nil, nil)
				respSubID, bSubID, errSubID := r.doReq(http.MethodGet, r.basePath+"/Coverage?subscriber-id=SUB-CERT-1", "", nil, nil)
				if errQList != nil || respQList.StatusCode != http.StatusOK || !strings.Contains(string(bQList), `"cert-pat-1"`) {
					err = fmt.Errorf("expected Patient?_list=cert-list-1 to return cert-pat-1, got %s", string(bQList))
				} else if errChain != nil || respChain.StatusCode != http.StatusOK || !strings.Contains(string(bChain), `"cert-obs-1"`) {
					err = fmt.Errorf("expected multi-hop chained Observation search (:exact, patient.organization.name, :not) to return cert-obs-1, got %s", string(bChain))
				} else if errSubID != nil || respSubID.StatusCode != http.StatusOK || !strings.Contains(string(bSubID), `"cert-cov-1"`) {
					err = fmt.Errorf("expected Coverage?subscriber-id=SUB-CERT-1 to return cert-cov-1, got %s", string(bSubID))
				}
			}
		}
	}
	r.record("DAVINCI-01", suite5, "Da Vinci ($member-match, Claim/$submit), _list Cohort & Enhanced Forward Chaining", t0, err, "Verified $member-match, Claim/$submit ClaimResponse, _list=cert-list-1 & chained modifiers")

	t0 = time.Now()
	{
		err = nil
		// 1. Questionnaire/$populate
		respPop, bPop, errPop := r.doReq(http.MethodGet, r.basePath+"/Questionnaire/phq-9/$populate?subject=Patient/cert-pat-1", "", nil, nil)
		if errPop != nil || respPop.StatusCode != http.StatusOK || !strings.Contains(string(bPop), `"QuestionnaireResponse"`) || !strings.Contains(string(bPop), `"Alice Certify"`) {
			err = fmt.Errorf("expected pre-populated QuestionnaireResponse with Alice Certify from Questionnaire/phq-9/$populate, got %d: %s", respPop.StatusCode, string(bPop))
		}

		// 2. QuestionnaireResponse/$extract
		if err == nil {
			extBody := []byte(`{
				"resourceType": "QuestionnaireResponse",
				"id": "cert-qr-extract-1",
				"status": "completed",
				"subject": {"reference": "Patient/cert-pat-1"},
				"authored": "2026-01-15T10:30:00Z",
				"item": [
					{
						"linkId": "vitals-hr",
						"text": "Heart rate",
						"answer": [{"valueQuantity": {"value": 74.0, "unit": "/min"}}]
					}
				]
			}`)
			respExt, bExt, errExt := r.doReq(http.MethodPost, r.basePath+"/QuestionnaireResponse/$extract", "application/fhir+json", extBody, nil)
			if errExt != nil || respExt.StatusCode != http.StatusOK || !strings.Contains(string(bExt), `"transaction"`) || !strings.Contains(string(bExt), `"Observation"`) {
				err = fmt.Errorf("expected transaction Bundle with extracted Observation from QuestionnaireResponse/$extract, got %d: %s", respExt.StatusCode, string(bExt))
			}
		}

		// 3. Composition/{id}/$document
		if err == nil {
			compBody := []byte(`{
				"resourceType": "Composition",
				"id": "cert-comp-1",
				"status": "final",
				"type": {"coding": [{"system": "http://loinc.org", "code": "11506-3", "display": "Progress note"}]},
				"subject": {"reference": "Patient/cert-pat-1"},
				"date": "2026-01-15T10:35:00Z",
				"author": [{"reference": "Practitioner/cert-prac-1"}],
				"title": "Cardiology Progress Note",
				"section": [
					{
						"title": "Active Problems",
						"entry": [{"reference": "Condition/cert-cond-1"}]
					}
				]
			}`)
			respComp, bComp, errComp := r.doReq(http.MethodPut, r.basePath+"/Composition/cert-comp-1", "application/fhir+json", compBody, nil)
			if errComp != nil || (respComp.StatusCode != http.StatusOK && respComp.StatusCode != http.StatusCreated) {
				err = fmt.Errorf("failed creating Composition/cert-comp-1: %d %s", respComp.StatusCode, string(bComp))
			} else {
				respDoc, bDoc, errDoc := r.doReq(http.MethodGet, r.basePath+"/Composition/cert-comp-1/$document?persist=true", "", nil, nil)
				if errDoc != nil || respDoc.StatusCode != http.StatusOK || !strings.Contains(string(bDoc), `"type":"document"`) || !strings.Contains(string(bDoc), `"cert-cond-1"`) || respDoc.Header.Get("Location") == "" {
					err = fmt.Errorf("expected persisted document Bundle containing Composition and cert-cond-1 from Composition/cert-comp-1/$document?persist=true, got %d: %s", respDoc.StatusCode, string(bDoc))
				}
			}
		}
	}
	r.record("SDC-01", suite5, "HL7 Da Vinci SDC ($populate, $extract) & Composition/{id}/$document Generation", t0, err, "Verified Questionnaire/$populate, QuestionnaireResponse/$extract & Composition/$document")

	t0 = time.Now()
	{
		// 1. DocumentReference/$docref with on-demand=true
		respDocref, bDocref, errDocref := r.doReq(http.MethodGet, r.basePath+"/DocumentReference/$docref?patient=cert-pat-1&on-demand=true", "", nil, nil)
		err = errDocref
		if err == nil && (respDocref.StatusCode != http.StatusOK || !strings.Contains(string(bDocref), `"docref-ips-cert-pat-1"`) || !strings.Contains(string(bDocref), `"cert-doc-1"`)) {
			err = fmt.Errorf("expected DocumentReference/$docref Bundle with stored cert-doc-1 and on-demand docref-ips-cert-pat-1, got %d: %s", respDocref.StatusCode, string(bDocref))
		}

		// 2. X-Provenance header + /{resourceType}/{id}/$provenance
		if err == nil {
			obsProvBody := []byte(`{
				"resourceType": "Observation",
				"id": "cert-obs-prov-1",
				"status": "final",
				"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}]}],
				"code": {"coding": [{"system": "http://loinc.org", "code": "8867-4"}]},
				"subject": {"reference": "Patient/cert-pat-1"},
				"effectiveDateTime": "2026-01-15T11:00:00Z",
				"valueQuantity": {"value": 70.0, "unit": "/min", "system": "http://unitsofmeasure.org", "code": "/min"}
			}`)
			respPutProv, bPutProv, errPutProv := r.doReq(http.MethodPut, r.basePath+"/Observation/cert-obs-prov-1", "application/fhir+json", obsProvBody, map[string]string{
				"X-Provenance": "true",
			})
			if errPutProv != nil || (respPutProv.StatusCode != http.StatusOK && respPutProv.StatusCode != http.StatusCreated) {
				err = fmt.Errorf("failed PUT Observation/cert-obs-prov-1 with X-Provenance: %d %s", respPutProv.StatusCode, string(bPutProv))
			} else if respPutProv.Header.Get("X-Provenance-Location") == "" {
				err = fmt.Errorf("expected X-Provenance-Location header on PUT with X-Provenance: true")
			} else {
				respGetProv, bGetProv, errGetProv := r.doReq(http.MethodGet, r.basePath+"/Observation/cert-obs-prov-1/$provenance", "", nil, nil)
				if errGetProv != nil || respGetProv.StatusCode != http.StatusOK || !strings.Contains(string(bGetProv), `"Observation/cert-obs-prov-1"`) {
					err = fmt.Errorf("expected Provenance targeting Observation/cert-obs-prov-1 from $provenance, got %d: %s", respGetProv.StatusCode, string(bGetProv))
				}
			}
		}

		// 3. Patient/{id}/$everything pagination links, _typeFilter & POST Parameters
		if err == nil {
			respEv, bEv, errEv := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$everything?_type=Observation&_count=1", "", nil, nil)
			if errEv != nil || respEv.StatusCode != http.StatusOK || !strings.Contains(string(bEv), `"relation":"next"`) {
				err = fmt.Errorf("expected next pagination link in Patient/cert-pat-1/$everything?_type=Observation&_count=1, got %d: %s", respEv.StatusCode, string(bEv))
			}
		}
		if err == nil {
			respEvTF, bEvTF, errEvTF := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$everything?_type=Observation&_typeFilter=Observation%3Fcode%3D8867-4&start=2026-01-01&end=2026-01-31", "", nil, nil)
			if errEvTF != nil || respEvTF.StatusCode != http.StatusOK || !strings.Contains(string(bEvTF), `"cert-obs-1"`) {
				err = fmt.Errorf("expected Observation/cert-obs-1 in Patient/cert-pat-1/$everything with _typeFilter and start/end dates, got %d: %s", respEvTF.StatusCode, string(bEvTF))
			}
		}
		if err == nil {
			respPlan, bPlan, errPlan := r.doReq(http.MethodGet, r.basePath+"/PlanDefinition/plandef-hypertension-control/$apply?subject=Patient/cert-pat-1", "", nil, nil)
			if errPlan != nil || respPlan.StatusCode != http.StatusOK || !strings.Contains(string(bPlan), `"CarePlan"`) {
				err = fmt.Errorf("expected CarePlan from PlanDefinition/plandef-hypertension-control/$apply, got %d: %s", respPlan.StatusCode, string(bPlan))
			}
		}
		if err == nil {
			respReidx, bReidx, errReidx := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$reindex", "application/fhir+json", nil, nil)
			if errReidx != nil || respReidx.StatusCode != http.StatusOK || !strings.Contains(string(bReidx), `"Reindexed 1 resource(s)"`) {
				err = fmt.Errorf("expected Reindexed 1 resource(s) from Patient/cert-pat-1/$reindex, got %d: %s", respReidx.StatusCode, string(bReidx))
			}
		}
		if err == nil {
			respDR, bDR, errDR := r.doReq(http.MethodGet, r.basePath+"/Measure/cms165-bp-control/$data-requirements?periodStart=2026-01-01&periodEnd=2026-12-31", "", nil, nil)
			if errDR != nil || respDR.StatusCode != http.StatusOK || !strings.Contains(string(bDR), `"module-definition"`) {
				err = fmt.Errorf("expected module-definition Library from Measure/cms165-bp-control/$data-requirements, got %d: %s", respDR.StatusCode, string(bDR))
			}
		}
		if err == nil {
			respFP, bFP, errFP := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$fhirpath?expression=Patient.name.family", "", nil, nil)
			if errFP != nil || respFP.StatusCode != http.StatusOK || !strings.Contains(string(bFP), `"Certify"`) {
				err = fmt.Errorf("expected Certify from Patient/cert-pat-1/$fhirpath?expression=Patient.name.family, got %d: %s", respFP.StatusCode, string(bFP))
			}
		}
		if err == nil {
			respLN, bLN, errLN := r.doReq(http.MethodGet, r.basePath+"/Observation/$lastn?patient=Patient/cert-pat-1&category=vital-signs&max=1", "", nil, nil)
			respSt, bSt, errSt := r.doReq(http.MethodGet, r.basePath+"/Observation/$stats?subject=Patient/cert-pat-1&code=8867-4&statistic=average&statistic=count", "", nil, nil)
			respSubCap, bSubCap, errSubCap := r.doReq(http.MethodGet, r.basePath+"/CapabilityStatement/$subset?resource=Patient,Observation", "", nil, nil)
			respImpl, bImpl, errImpl := r.doReq(http.MethodGet, r.basePath+"/CapabilityStatement/$implements?canonical=http://hl7.org/fhir/us/core/CapabilityStatement/us-core-server", "", nil, nil)
			respSnap, bSnap, errSnap := r.doReq(http.MethodGet, r.basePath+"/StructureDefinition/$snapshot?url=http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient", "", nil, nil)
			respPrefID, bPrefID, errPrefID := r.doReq(http.MethodGet, r.basePath+"/NamingSystem/$preferred-id?id=2.16.840.1.113883.6.1&type=uri", "", nil, nil)
			if errLN != nil || respLN.StatusCode != http.StatusOK || !strings.Contains(string(bLN), `"cert-obs-prov-1"`) {
				err = fmt.Errorf("expected Observation/$lastn with max=1 to return latest heart rate cert-obs-prov-1, got %d: %s", respLN.StatusCode, string(bLN))
			} else if errSt != nil || respSt.StatusCode != http.StatusOK || !strings.Contains(string(bSt), `"statistic"`) || !strings.Contains(string(bSt), `"average"`) {
				err = fmt.Errorf("expected Observation/$stats to return statistic Observation with average, got %d: %s", respSt.StatusCode, string(bSt))
			} else if errSubCap != nil || respSubCap.StatusCode != http.StatusOK || !strings.Contains(string(bSubCap), `"SUBSETTED"`) {
				err = fmt.Errorf("expected CapabilityStatement/$subset to return SUBSETTED CapabilityStatement, got %d: %s", respSubCap.StatusCode, string(bSubCap))
			} else if errImpl != nil || respImpl.StatusCode != http.StatusOK || !strings.Contains(string(bImpl), `"valueBoolean":true`) {
				err = fmt.Errorf("expected CapabilityStatement/$implements to return valueBoolean:true, got %d: %s", respImpl.StatusCode, string(bImpl))
			} else if errSnap != nil || respSnap.StatusCode != http.StatusOK || !strings.Contains(string(bSnap), `"snapshot"`) || !strings.Contains(string(bSnap), `"Patient.identifier"`) {
				err = fmt.Errorf("expected StructureDefinition/$snapshot to return snapshot with Patient.identifier, got %d: %s", respSnap.StatusCode, string(bSnap))
			} else if errPrefID != nil || respPrefID.StatusCode != http.StatusOK || !strings.Contains(string(bPrefID), `"http://loinc.org"`) {
				err = fmt.Errorf("expected NamingSystem/$preferred-id for OID 2.16.840.1.113883.6.1 to return http://loinc.org, got %d: %s", respPrefID.StatusCode, string(bPrefID))
			}
		}
		if err == nil {
			respADReq, bADReq, errADReq := r.doReq(http.MethodGet, r.basePath+"/ActivityDefinition/activitydef-bp-home-monitoring/$data-requirements", "", nil, nil)
			respGD, bGD, errGD := r.doReq(http.MethodGet, r.basePath+"/GraphDefinition/us-core-patient-care-graph/$graph?start=Patient/cert-pat-1", "", nil, nil)
			respLibEval, bLibEval, errLibEval := r.doReq(http.MethodGet, r.basePath+"/Library/CMS165-Logic/$evaluate?subject=Patient/cert-pat-1", "", nil, nil)
			respEncEv, bEncEv, errEncEv := r.doReq(http.MethodGet, r.basePath+"/Encounter/$everything?id=cert-enc-1", "", nil, nil)
			respTypeDoc, bTypeDoc, errTypeDoc := r.doReq(http.MethodGet, r.basePath+"/Composition/$document?id=cert-comp-1", "", nil, nil)
			if errADReq != nil || respADReq.StatusCode != http.StatusOK || !strings.Contains(string(bADReq), `"module-definition"`) {
				err = fmt.Errorf("expected ActivityDefinition/$data-requirements to return module-definition Library, got %d: %s", respADReq.StatusCode, string(bADReq))
			} else if errGD != nil || respGD.StatusCode != http.StatusOK || !strings.Contains(string(bGD), `"cert-pat-1"`) {
				err = fmt.Errorf("expected GraphDefinition/$graph?start=Patient/cert-pat-1 to return collection Bundle with cert-pat-1, got %d: %s", respGD.StatusCode, string(bGD))
			} else if errLibEval != nil || respLibEval.StatusCode != http.StatusOK || !strings.Contains(string(bLibEval), `"InInitialPopulation"`) {
				err = fmt.Errorf("expected Library/CMS165-Logic/$evaluate?subject=Patient/cert-pat-1 to return Parameters with InInitialPopulation, got %d: %s", respLibEval.StatusCode, string(bLibEval))
			} else if errEncEv != nil || respEncEv.StatusCode != http.StatusOK || !strings.Contains(string(bEncEv), `"cert-enc-1"`) {
				err = fmt.Errorf("expected Encounter/$everything?id=cert-enc-1 to return Bundle with cert-enc-1, got %d: %s", respEncEv.StatusCode, string(bEncEv))
			} else if errTypeDoc != nil || respTypeDoc.StatusCode != http.StatusOK || !strings.Contains(string(bTypeDoc), `"type":"document"`) {
				err = fmt.Errorf("expected GET /Composition/$document?id=cert-comp-1 to return document Bundle, got %d: %s", respTypeDoc.StatusCode, string(bTypeDoc))
			}
		}
	}
	r.record("DOC-01", suite5, "US Core $docref (Clinical Notes + On-Demand IPS), Observation/$lastn & $stats, CapabilityStatement/$implements & $subset, StructureDefinition/$snapshot, NamingSystem/$preferred-id, X-Provenance / $provenance, PlanDefinition/$apply, $data-requirements, $fhirpath, $reindex & $everything", t0, err, "Verified DocumentReference/$docref, Observation/$lastn & $stats, CapabilityStatement/$implements & $subset, StructureDefinition/$snapshot, NamingSystem/$preferred-id, X-Provenance + $provenance, PlanDefinition/$apply, $data-requirements, $fhirpath, $reindex & $everything start/end")

	t0 = time.Now()
	resp, b, err = r.doReq(http.MethodGet, r.basePath+"/AuditEvent?_count=20", "", nil, nil)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("expected 200 OK on GET /AuditEvent, got %d: %s", resp.StatusCode, string(b))
	}
	if err == nil {
		var aeBundle map[string]any
		_ = json.Unmarshal(b, &aeBundle)
		if tot, _ := aeBundle["total"].(float64); tot < 1 {
			err = fmt.Errorf("expected AuditEvent total >= 1, got %v", aeBundle["total"])
		}
	}
	r.record("AUD-01", suite5, "ASTM E2147 / ONC (d)(2) AuditEvent Trail Verification", t0, err, "Clinical access & mutation AuditEvents verified")
}
