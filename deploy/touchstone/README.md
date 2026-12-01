# AEGIS Touchstone Conformance Harness

Flint integrates with **AEGIS Touchstone** in two modes via [`touchstone_client.py`](./touchstone_client.py) and [`run_touchstone_conformance.sh`](./run_touchstone_conformance.sh):

1. **Local Continuous Conformance (`--mode local`, default in PR CI)**
   - Executes all 12 declarative HL7 FHIR R4 / Touchstone Connectathon `TestScript` suites (`server/testdata/testscripts-r4/ts-01..ts-12`) against a live `flintd` server (`POST /TestScript/$evaluate` JSON and `PUT /TestScript/{id}` + `GET /TestScript/{id}/$evaluate` XML), verifying `100.0%` scores.
   - Runs HL7 Java `validator_cli.jar` v7.0.8 (`-version 4.0.1`) over `ts-09..ts-12` `TestScript` definitions and all 12 emitted `TestReport` resources (`0` errors / `0` fatals).
   - Verifies the AEGIS Touchstone REST API client against a local HTTP mock (`test_touchstone_client.py`).

   Run locally (uses Docker `eclipse-temurin:21-jdk` automatically when Java 21 is not installed locally):
   ```bash
   USE_DOCKER=true bash deploy/touchstone/run_touchstone_conformance.sh
   ```

2. **Live AEGIS Touchstone Cloud API Execution (`--mode cloud`)**
   - Uses AEGIS Touchstone's RESTful CI endpoints (`https://touchstone.aegis.net/touchstone/api`):
     - `POST /authenticate` (Basic Auth -> session `API-Key`) or pre-configured `TOUCHSTONE_API_KEY`
     - `POST /testExecution` (`{"testSetup": "<TOUCHSTONE_TEST_SETUP>"}`)
     - `GET /testExecution/{id}` polling & `GET /testExecution/{id}/detail` retrieval

   **Setup steps for live Touchstone runs:**
   1. Expose a publicly reachable TLS `1.2+` Flint endpoint (either an external server like `flintd --tls-cert-file=... --tls-key-file=...` or the built-in **GitHub Actions + Tailscale Funnel** mode below).
   2. Register a Test System and Test Setup in the Touchstone web portal pointing to your Flint base URL.
   3. Configure repository secrets/variables on GitHub (`Settings -> Secrets and variables -> Actions`):
      - Secrets: `TOUCHSTONE_API_KEY` (or `TOUCHSTONE_USERNAME` + `TOUCHSTONE_PASSWORD`)
      - Variable (or `workflow_dispatch` input): `TOUCHSTONE_TEST_SETUP`
   4. Trigger `.github/workflows/touchstone-conformance.yml` (or set those variables locally before running `run_touchstone_conformance.sh`). In GitHub Actions, `--mode local` runs on every PR and `push` to `main`, while `--mode cloud` runs in a serialized `aegis-touchstone-cloud` concurrency group gated to `push` on `main`, `workflow_dispatch`, and the nightly `schedule` (`0 6 * * *`).

   **Zero-hosting CI option (GitHub Actions + Tailscale Funnel):**
   If you add `TS_OAUTH_CLIENT_ID` and `TS_OAUTH_SECRET` repository secrets, the `touchstone-cloud` job automatically boots `flintd` (SQLite), seeds `/fhir/r4/demo`, and exposes it over TLS `1.2+` at `https://<hostname>.<tailnet>.ts.net/fhir/r4/demo` only for the duration of the job:
   - **Tailscale Admin Console setup:**
     1. Enable **MagicDNS** and **HTTPS Certificates** (`DNS` settings).
     2. Grant `funnel` and `tagOwners` in ACLs for `tag:touchstone-ci` (or customize `vars.TS_FUNNEL_TAG`).
     3. Create an **OAuth client** with `Auth Keys (Write)` scoped to `tag:touchstone-ci` and store `TS_OAUTH_CLIENT_ID` / `TS_OAUTH_SECRET` in GitHub Actions secrets.
     4. Optionally set `vars.TS_FUNNEL_HOSTNAME` (default: `flint-touchstone`) and `vars.TS_FUNNEL_TAG` (default: `tag:touchstone-ci`).
   - **One-time Touchstone UI registration:** Dispatch `touchstone-conformance.yml` with `hold_seconds=180` (and `test_setup` blank) to keep `https://flint-touchstone.<tailnet>.ts.net/fhir/r4/demo` live while you save the Test System in the Touchstone portal.
   - **Certificate rate-limit protection:** Tailscale's `/tmp/tailscale-state/certs` directory is cached monthly in GitHub Actions encrypted with `TS_OAUTH_SECRET` so repeated CI runs do not exhaust Let's Encrypt duplicate-certificate rate limits or expose private keys in plaintext caches.
