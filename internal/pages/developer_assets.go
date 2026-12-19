package pages

import (
	"io"
	"net/http"

	"github.com/openpak/website/openapi"
)

func workspaceAssets() http.Handler {
	mux := http.NewServeMux()
	registerDeveloperRequests(mux, nil)
	mux.HandleFunc("GET /openpak.postman_collection.json", func(w http.ResponseWriter, r *http.Request) {
		data, err := openapi.Postman()
		if err != nil {
			http.Error(w, "Collection unavailable", 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="OpenPak.postman_collection.json"`)
		w.Write(data)
	})
	for name, spec := range map[string][]byte{"openapi": openapi.V1, "registry": openapi.V2, "sites": openapi.Sites} {
		mux.HandleFunc("GET /"+name+".yaml", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/yaml")
			w.Write(spec)
		})
	}
	mux.HandleFunc("GET /scalar.js", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, "web/developer/scalar.js") })
	mux.HandleFunc("GET /license", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, "web/developer/LICENSE") })
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>OpenPak · Developer API</title><style>body{margin:0;font:14px system-ui}nav.top{background:#10263b;color:white;display:flex;align-items:center;gap:1.5rem;padding:14px 22px;flex-wrap:wrap}nav.top a{color:#d2edff;text-decoration:none}nav.top a:hover{text-decoration:underline}</style><nav class="top"><strong>OpenPak Developer</strong><a href="/">Core v1</a><a href="/?api=sites">Open sites</a><a href="/?api=registry">Network v2</a><a href="https://openpak.org/account/developers">Access</a><a href="https://docs.openpak.org/contributors/developer-api/">Guide</a><a href="/openpak.postman_collection.json">Download Postman collection</a><a href="/license">Scalar license</a><small>Live API · Use a test account</small></nav><div id="app"></div><script src="/scalar.js"></script><script src="/init.js"></script></html>`)
	})
	mux.HandleFunc("GET /init.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		io.WriteString(w, `const api = new URLSearchParams(location.search).get("api")
Scalar.createApiReference("#app", {
 url: "/" + (["sites","registry"].includes(api) ? api : "openapi") + ".yaml",
 withDefaultFonts: false, persistAuth: false, showDeveloperTools: "never",
 hideTestRequestButton: api === "registry", hideClientButton: api === "registry",
 customFetch: async (input, init) => {
   const req = new Request(input, init)
   const url = new URL(req.url)
   if (url.origin === location.origin) return fetch(req, {credentials: "same-origin"})
   if (!["https://openpak.org", "https://splat.openpak.org", "https://verse.openpak.org", "https://crossing.openpak.org", "https://status.openpak.org"].includes(url.origin))
     throw new Error("This operation requires a separate authorized client")
   const headers = new Headers(req.headers)
   headers.set("X-OpenPak-Client", "workspace")
   return fetch("/request/" + url.host + url.pathname + url.search, {
     method: req.method, headers, signal: req.signal, redirect: "error",
     body: req.body ? await req.arrayBuffer() : undefined
   })
 }
})`)
	})
	return mux
}
