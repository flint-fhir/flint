package server

import (
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"strings"
)

func isValidDocsTenantSlug(tenant string) bool {
	if len(tenant) == 0 || len(tenant) > 64 {
		return false
	}
	for i := 0; i < len(tenant); i++ {
		c := tenant[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if i == 0 {
			if !isAlphaNum {
				return false
			}
			continue
		}
		if !isAlphaNum && c != '-' && c != '_' && c != '.' {
			return false
		}
	}
	return !strings.Contains(tenant, "..")
}

// handleDocsUI serves GET /fhir/r4/$docs and GET /fhir/r4/{tenant}/$docs — a self-contained
// interactive OpenAPI 3.1 & FHIR R4 Conformance Explorer with zero external runtime dependencies.
func (s *Server) handleDocsUI(w http.ResponseWriter, r *http.Request) {
	tenant := strings.TrimSpace(r.PathValue("tenant"))
	if tenant == "" {
		tenant = strings.TrimSpace(r.URL.Query().Get("tenant"))
	}
	if tenant == "" {
		tenant = "demo"
	}
	if !isValidDocsTenantSlug(tenant) {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "invalid tenant identifier")
		return
	}

	tenantHTML := html.EscapeString(tenant)
	tenantURL := url.PathEscape(tenant)
	tenantJSBytes, _ := json.Marshal(tenant)

	htmlBody := strings.NewReplacer(
		"{{TENANT_HTML}}", tenantHTML,
		"{{TENANT_URL}}", tenantURL,
		"{{TENANT_JS}}", string(tenantJSBytes),
	).Replace(docsHTMLTemplate)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(htmlBody))
}

const docsHTMLTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Flint FHIR R4 API, SMART v2 Sandbox &amp; Conformance Explorer ({{TENANT_HTML}})</title>
  <style>
    :root {
      --bg: #0f172a;
      --panel: #1e293b;
      --border: #334155;
      --text: #f8fafc;
      --muted: #94a3b8;
      --accent: #f97316;
      --green: #22c55e;
      --blue: #38bdf8;
      --purple: #a855f7;
      --red: #ef4444;
    }
    * { box-sizing: border-box; }
    body {
      margin: 0;
      font-family: ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
      background: var(--bg);
      color: var(--text);
      line-height: 1.5;
    }
    header {
      background: #020617;
      border-bottom: 1px solid var(--border);
      padding: 1.25rem 2rem;
      display: flex;
      justify-content: space-between;
      align-items: center;
      flex-wrap: wrap;
      gap: 1rem;
    }
    .brand { display: flex; align-items: center; gap: 0.75rem; flex-wrap: wrap; }
    .brand h1 { margin: 0; font-size: 1.35rem; font-weight: 700; }
    .badge {
      background: rgba(249, 115, 22, 0.15);
      color: var(--accent);
      border: 1px solid rgba(249, 115, 22, 0.4);
      padding: 0.2rem 0.6rem;
      border-radius: 999px;
      font-size: 0.75rem;
      font-weight: 600;
    }
    .controls { display: flex; gap: 0.6rem; align-items: center; flex-wrap: wrap; }
    input[type="text"], select, textarea {
      background: var(--panel);
      border: 1px solid var(--border);
      color: var(--text);
      padding: 0.45rem 0.75rem;
      border-radius: 0.375rem;
      font-size: 0.85rem;
    }
    input[type="text"] { min-width: 240px; }
    textarea {
      width: 100%;
      min-height: 130px;
      font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
      font-size: 0.8rem;
      background: #020617;
    }
    .btn {
      background: var(--accent);
      color: #fff;
      border: none;
      padding: 0.45rem 0.85rem;
      border-radius: 0.375rem;
      font-weight: 600;
      font-size: 0.82rem;
      cursor: pointer;
      text-decoration: none;
    }
    .btn-secondary {
      background: #334155;
      color: var(--text);
    }
    .btn-green {
      background: #16a34a;
      color: #fff;
    }
    main { max-width: 1320px; margin: 0 auto; padding: 1.5rem 2rem; }
    h2 { font-size: 1.15rem; margin-top: 2rem; border-bottom: 1px solid var(--border); padding-bottom: 0.5rem; }
    table { width: 100%; border-collapse: collapse; background: var(--panel); border-radius: 0.5rem; overflow: hidden; font-size: 0.875rem; }
    th, td { text-align: left; padding: 0.65rem 0.9rem; border-bottom: 1px solid var(--border); }
    th { background: rgba(15, 23, 42, 0.6); color: var(--muted); font-weight: 600; }
    .status-ok { color: var(--green); font-weight: 600; }
    .workbench-panel {
      background: var(--panel);
      border: 1px solid var(--border);
      border-radius: 0.5rem;
      padding: 1rem;
      margin-bottom: 1.25rem;
    }
    .workbench-row {
      display: flex;
      gap: 0.6rem;
      align-items: center;
      flex-wrap: wrap;
      margin-bottom: 0.75rem;
    }
    .recipes-grid {
      display: grid;
      grid-template-columns: repeat(auto-fill, minmax(290px, 1fr));
      gap: 0.75rem;
      margin-bottom: 1.25rem;
    }
    .recipe-card {
      background: var(--panel);
      border: 1px solid var(--border);
      border-radius: 0.5rem;
      padding: 0.85rem 1rem;
      display: flex;
      flex-direction: column;
      justify-content: space-between;
      gap: 0.5rem;
    }
    .recipe-title { font-weight: 700; font-size: 0.9rem; color: var(--text); }
    .recipe-desc { font-size: 0.78rem; color: var(--muted); }
    .endpoint-card {
      background: var(--panel);
      border: 1px solid var(--border);
      border-radius: 0.5rem;
      margin-bottom: 0.75rem;
      padding: 0.85rem 1rem;
    }
    .endpoint-header { display: flex; align-items: center; gap: 0.75rem; justify-content: space-between; flex-wrap: wrap; }
    .method {
      font-weight: 700;
      font-size: 0.75rem;
      padding: 0.2rem 0.55rem;
      border-radius: 0.25rem;
      text-transform: uppercase;
      min-width: 64px;
      text-align: center;
    }
    .method-GET { background: rgba(56, 189, 248, 0.15); color: var(--blue); }
    .method-POST { background: rgba(34, 197, 94, 0.15); color: var(--green); }
    .method-PUT { background: rgba(168, 85, 247, 0.15); color: var(--purple); }
    .method-PATCH { background: rgba(234, 179, 8, 0.15); color: #eab308; }
    .method-DELETE { background: rgba(239, 68, 68, 0.15); color: var(--red); }
    code { font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace; font-size: 0.85rem; }
    pre {
      background: #020617;
      border: 1px solid var(--border);
      border-radius: 0.375rem;
      padding: 0.75rem;
      overflow-x: auto;
      font-size: 0.8rem;
      margin-top: 0.6rem;
      max-height: 520px;
    }
  </style>
</head>
<body>
  <header>
    <div class="brand">
      <h1>🔥 Flint FHIR R4 API &amp; SMART v2 Sandbox</h1>
      <span class="badge">FHIR R4 4.0.1</span>
      <span class="badge">google/fhir Proto3 Wire + Pluggable Store</span>
      <span class="badge">US Core $docref, $provenance, SQL-on-FHIR v2 &amp; $export</span>
      <span class="badge">138-Check Certification ($certify)</span>
    </div>
    <div class="controls" id="smart-token-minter">
      <input type="text" id="bearerToken" placeholder="SMART v2 Bearer JWT (or click Mint below)..." />
      <button class="btn btn-secondary" onclick="mintToken('system/*.cruds', '')">Mint System Admin Token</button>
      <button class="btn btn-secondary" onclick="mintToken('patient/*.rs', 'example-patient-1')">Mint Patient Token (example-patient-1)</button>
      <button class="btn btn-secondary" onclick="mintToken('patient/Observation.rs?category=vital-signs', 'example-patient-1')">Mint Granular Vital-Signs Token</button>
      <a class="btn" href="/fhir/r4/{{TENANT_URL}}/openapi.json" target="_blank">OpenAPI 3.1 JSON</a>
      <a class="btn" href="/fhir/r4/{{TENANT_URL}}/metadata" target="_blank">CapabilityStatement</a>
    </div>
  </header>
  <main>
    <h2 id="recipe-runner">1. 1-Click Clinical Recipe Runner</h2>
    <div class="recipes-grid" id="recipesGrid"></div>

    <h2>2. Interactive FHIR R4 Request Workbench &amp; Live Response Inspector</h2>
    <div class="workbench-panel" id="request-workbench">
      <div class="workbench-row">
        <select id="reqMethod">
          <option value="GET">GET</option>
          <option value="POST">POST</option>
          <option value="PUT">PUT</option>
          <option value="PATCH">PATCH</option>
          <option value="DELETE">DELETE</option>
        </select>
        <input type="text" id="reqPath" value="/Patient/example-patient-1/$summary" style="flex: 1; min-width: 320px;" />
        <input type="text" id="reqXProvenance" placeholder="Optional X-Provenance header (e.g. true)" style="min-width: 240px;" />
        <button class="btn btn-green" onclick="executeWorkbench()">Execute Request</button>
        <button class="btn btn-secondary" onclick="copyAsCurl()">Copy as curl</button>
      </div>
      <textarea id="reqBody" placeholder="Optional JSON Request Body (for POST / PUT / PATCH)..."></textarea>
      <pre id="liveOutput">Select a Clinical Recipe above or click "Execute Request" to inspect live FHIR R4 JSON / NDJSON output.</pre>
    </div>

    <h2>3. FHIR R4 / US Core / ONC (g)(10) Conformance Matrix</h2>
    <table>
      <thead>
        <tr>
          <th>Category</th>
          <th>Capability</th>
          <th>Specification</th>
          <th>Endpoint / Target</th>
          <th>Status</th>
        </tr>
      </thead>
      <tbody id="matrixBody"></tbody>
    </table>

    <h2>4. Interactive OpenAPI 3.1 Endpoint Catalog</h2>
    <div id="endpointsContainer">Loading OpenAPI 3.1 specification...</div>
  </main>
  <script>
    const tenant = {{TENANT_JS}};
    const specUrl = "/fhir/r4/" + tenant + "/openapi.json";

    const clinicalRecipes = [
      {
        title: "1. International Patient Summary ($summary)",
        desc: "Assemble an HL7 IPS document Bundle (LOINC 60591-5) for example-patient-1.",
        method: "GET",
        path: "/Patient/example-patient-1/$summary",
        xProv: "",
        body: ""
      },
      {
        title: "2. US Core Clinical Notes ($docref)",
        desc: "Fetch stored clinical notes + on-demand base64 IPS DocumentReference for example-patient-1.",
        method: "GET",
        path: "/DocumentReference/$docref?patient=example-patient-1&on-demand=true",
        xProv: "",
        body: ""
      },
      {
        title: "3. Longitudinal Patient Compartment ($everything)",
        desc: "Retrieve Patient/example-patient-1 compartment filtered by _type with pagination links.",
        method: "GET",
        path: "/Patient/example-patient-1/$everything?_type=Patient,Condition,Observation&_count=10",
        xProv: "",
        body: ""
      },
      {
        title: "4. SDC Form Pre-Population ($populate)",
        desc: "Pre-populate a PHQ-9 QuestionnaireResponse from Patient/example-patient-1 demographics & vitals.",
        method: "POST",
        path: "/Questionnaire/$populate",
        xProv: "",
        body: JSON.stringify({
          resourceType: "Parameters",
          parameter: [
            { name: "subject", valueReference: { reference: "Patient/example-patient-1" } },
            {
              name: "questionnaire",
              resource: {
                resourceType: "Questionnaire",
                id: "sandbox-phq2",
                status: "active",
                item: [
                  { linkId: "pat-name", text: "Patient Name", type: "string" },
                  { linkId: "pat-dob", text: "Birth Date", type: "date" }
                ]
              }
            }
          ]
        }, null, 2)
      },
      {
        title: "5. SDC Clinical Extraction + Auto-Provenance ($extract)",
        desc: "Extract coded Observations from a QuestionnaireResponse and automatically generate US Core Provenance.",
        method: "POST",
        path: "/QuestionnaireResponse/$extract",
        xProv: "",
        body: JSON.stringify({
          resourceType: "QuestionnaireResponse",
          id: "qr-sandbox-1",
          status: "completed",
          subject: { reference: "Patient/example-patient-1" },
          item: [
            {
              linkId: "heart-rate",
              text: "Heart Rate",
              code: [{ system: "http://loinc.org", code: "8867-4", display: "Heart rate" }],
              answer: [{ valueQuantity: { value: 72, unit: "/min", system: "http://unitsofmeasure.org", code: "/min" } }]
            }
          ]
        }, null, 2)
      },
      {
        title: "6. Write Observation with X-Provenance Lineage",
        desc: "Create a US Core Vital Signs Observation with X-Provenance: true to auto-record Provenance.",
        method: "POST",
        path: "/Observation",
        xProv: "true",
        body: JSON.stringify({
          resourceType: "Observation",
          status: "final",
          category: [{ coding: [{ system: "http://terminology.hl7.org/CodeSystem/observation-category", code: "vital-signs" }] }],
          code: { coding: [{ system: "http://loinc.org", code: "8867-4", display: "Heart rate" }] },
          subject: { reference: "Patient/example-patient-1" },
          effectiveDateTime: "2025-02-01T10:00:00Z",
          valueQuantity: { value: 74, unit: "/min", system: "http://unitsofmeasure.org", code: "/min" }
        }, null, 2)
      },
      {
        title: "7. Da Vinci PAS Prior Authorization (Claim/$submit)",
        desc: "Submit a FHIR R4 Claim for real-time adjudication and persistence of ClaimResponse.",
        method: "POST",
        path: "/Claim/$submit",
        xProv: "",
        body: JSON.stringify({
          resourceType: "Parameters",
          parameter: [
            {
              name: "resource",
              resource: {
                resourceType: "Claim",
                status: "active",
                type: { coding: [{ system: "http://terminology.hl7.org/CodeSystem/claim-type", code: "professional" }] },
                use: "preauthorization",
                patient: { reference: "Patient/example-patient-1" },
                created: "2025-02-01",
                provider: { reference: "Practitioner/example-practitioner-1" },
                priority: { coding: [{ code: "normal" }] },
                insurance: [{ sequence: 1, focal: true, coverage: { reference: "Coverage/example-coverage-1" } }],
                total: { value: 250.0, currency: "USD" }
              }
            }
          ]
        }, null, 2)
      },
      {
        title: "8. CMS165 Blood Pressure eCQM ($evaluate-measure)",
        desc: "Evaluate CMS165 Controlling High Blood Pressure across the tenant cohort.",
        method: "GET",
        path: "/Measure/cms165-bp-control/$evaluate-measure?periodStart=2020-01-01&periodEnd=2030-12-31",
        xProv: "",
        body: ""
      },
      {
        title: "9. CDS Hooks v2.0 Patient View",
        desc: "Invoke the built-in flint-patient-view CDS Hook for example-patient-1.",
        method: "POST",
        path: "/cds-services/flint-patient-view",
        xProv: "",
        body: JSON.stringify({
          hook: "patient-view",
          hookInstance: "sandbox-hook-001",
          context: { userId: "Practitioner/example-practitioner-1", patientId: "example-patient-1" }
        }, null, 2)
      },
      {
        title: "10. 138-Check Automated Certification ($certify)",
        desc: "Execute all 10 suites (138 checks) covering FHIR R4, US Core v6.1/v7.0, ONC (g)(10), SQL-on-FHIR v2, CQM, CDS Hooks, SDC, IPS, Da Vinci, 35+ National IGs & TestScript.",
        method: "GET",
        path: "/$certify",
        xProv: "",
        body: ""
      }
    ];

    function renderRecipes() {
      const grid = document.getElementById("recipesGrid");
      grid.innerHTML = clinicalRecipes.map((r, i) => ` + "`" + `
        <div class="recipe-card">
          <div>
            <div class="recipe-title">${r.title}</div>
            <div class="recipe-desc">${r.desc}</div>
          </div>
          <div style="display:flex; justify-content:space-between; align-items:center; margin-top:0.4rem;">
            <span class="method method-${r.method}">${r.method}</span>
            <button class="btn" onclick="loadAndRunRecipe(${i})">Load &amp; Run</button>
          </div>
        </div>
      ` + "`" + `).join("");
    }

    function loadAndRunRecipe(idx) {
      const r = clinicalRecipes[idx];
      document.getElementById("reqMethod").value = r.method;
      document.getElementById("reqPath").value = r.path;
      document.getElementById("reqXProvenance").value = r.xProv || "";
      document.getElementById("reqBody").value = r.body || "";
      executeWorkbench();
    }

    async function mintToken(scope, patient) {
      const out = document.getElementById("liveOutput");
      const form = new URLSearchParams();
      form.set("grant_type", "client_credentials");
      form.set("client_id", "flint-sandbox");
      form.set("scope", scope);
      if (patient) form.set("patient", patient);
      try {
        const resp = await fetch("/oauth2/token", {
          method: "POST",
          headers: { "Content-Type": "application/x-www-form-urlencoded" },
          body: form.toString()
        });
        const data = await resp.json();
        if (data.access_token) {
          document.getElementById("bearerToken").value = data.access_token;
          out.textContent = "Minted SMART v2 Bearer Token (scope: " + scope + (patient ? ", patient: " + patient : "") + ")\n\n" + JSON.stringify(data, null, 2);
        } else {
          out.textContent = "Token error:\n" + JSON.stringify(data, null, 2);
        }
      } catch (err) {
        out.textContent = "Token mint error: " + err;
      }
    }

    async function executeWorkbench() {
      const out = document.getElementById("liveOutput");
      const method = document.getElementById("reqMethod").value;
      const path = document.getElementById("reqPath").value.trim();
      const xProv = document.getElementById("reqXProvenance").value.trim();
      const body = document.getElementById("reqBody").value.trim();
      const token = document.getElementById("bearerToken").value.trim();

      const headers = {};
      if (token) headers["Authorization"] = "Bearer " + token;
      if (xProv) headers["X-Provenance"] = xProv;
      if (method === "POST" || method === "PUT" || method === "PATCH") {
        headers["Content-Type"] = method === "PATCH" && body.startsWith("[")
          ? "application/json-patch+json"
          : "application/fhir+json";
      }

      const fullUrl = path.startsWith("/fhir/r4") ? path : "/fhir/r4/" + tenant + (path === "/" ? "" : path);
      out.textContent = "Requesting " + method + " " + fullUrl + " ...";
      try {
        const opts = { method, headers };
        if ((method === "POST" || method === "PUT" || method === "PATCH") && body) {
          opts.body = body;
        }
        const resp = await fetch(fullUrl, opts);
        const text = await resp.text();
        let headerInfo = "HTTP " + resp.status + " (" + (resp.headers.get("Content-Type") || "") + ")";
        const loc = resp.headers.get("Location");
        const provLoc = resp.headers.get("X-Provenance-Location");
        if (loc) headerInfo += "\nLocation: " + loc;
        if (provLoc) headerInfo += "\nX-Provenance-Location: " + provLoc;
        out.textContent = headerInfo + "\n\n" + text;
      } catch (err) {
        out.textContent = "Error: " + err;
      }
    }

    function copyAsCurl() {
      const method = document.getElementById("reqMethod").value;
      const path = document.getElementById("reqPath").value.trim();
      const xProv = document.getElementById("reqXProvenance").value.trim();
      const body = document.getElementById("reqBody").value.trim();
      const token = document.getElementById("bearerToken").value.trim();
      const fullUrl = window.location.origin + (path.startsWith("/fhir/r4") ? path : "/fhir/r4/" + tenant + (path === "/" ? "" : path));

      let cmd = "curl -i -X " + method + " '" + fullUrl + "'";
      if (token) cmd += " \\\n  -H 'Authorization: Bearer " + token + "'";
      if (xProv) cmd += " \\\n  -H 'X-Provenance: " + xProv.replace(/'/g, "'\\''") + "'";
      if ((method === "POST" || method === "PUT" || method === "PATCH") && body) {
        cmd += " \\\n  -H 'Content-Type: application/fhir+json' \\\n  -d '" + body.replace(/'/g, "'\\''") + "'";
      }
      navigator.clipboard.writeText(cmd);
      document.getElementById("liveOutput").textContent = "Copied curl command to clipboard:\n\n" + cmd;
    }

    function runTryIt(path, method) {
      document.getElementById("reqMethod").value = method || "GET";
      document.getElementById("reqPath").value = path;
      executeWorkbench();
    }

    renderRecipes();

    fetch(specUrl)
      .then(r => r.json())
      .then(spec => {
        const matrix = spec["x-flint-conformance"] || [];
        const tbody = document.getElementById("matrixBody");
        tbody.innerHTML = matrix.map(row => ` + "`" + `
          <tr>
            <td><strong>${row.category}</strong></td>
            <td>${row.capability}</td>
            <td><code>${row.specification}</code></td>
            <td><code>${row.endpoint}</code></td>
            <td class="status-ok">✔ ${row.status}</td>
          </tr>
        ` + "`" + `).join("");

        const container = document.getElementById("endpointsContainer");
        const cards = [];
        for (const [path, methods] of Object.entries(spec.paths || {})) {
          for (const [method, details] of Object.entries(methods)) {
            const upper = method.toUpperCase();
            const tryBtn = (upper === "GET" && !path.includes("{"))
              ? ` + "`" + `<button class="btn" onclick="runTryIt('${path}', 'GET')">Try GET</button>` + "`" + `
              : ` + "`" + `<button class="btn btn-secondary" onclick="runTryIt('${path.replace("{id}", "example-patient-1")}', '${upper}')">Load in Workbench</button>` + "`" + `;
            cards.push(` + "`" + `
              <div class="endpoint-card">
                <div class="endpoint-header">
                  <div>
                    <span class="method method-${upper}">${upper}</span>
                    <code>/fhir/r4/${tenant}${path === "/" ? "" : path}</code>
                    <span style="color: var(--muted); margin-left: 0.5rem;">${details.summary || ""}</span>
                  </div>
                  <div>${tryBtn}</div>
                </div>
              </div>
            ` + "`" + `);
          }
        }
        container.innerHTML = cards.join("");
      });
  </script>
</body>
</html>
`
