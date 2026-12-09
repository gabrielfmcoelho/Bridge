package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/auth"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/database"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/dbtest"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
)

const testOpenAPI30 = `openapi: 3.0.1
info:
  title: Test API
  version: 1.0.0
servers:
  - url: https://test.example.com
paths:
  /things:
    get:
      operationId: listThings
      tags: [things]
  /things/{id}:
    delete:
      summary: Delete a thing
      tags: [things]
`

type catalogEnv struct {
	t      *testing.T
	d      *database.DB
	server *httptest.Server
	user   *models.User
}

func newCatalogEnv(t *testing.T) *catalogEnv { return newCatalogEnvOn(t, nil, "editor", 0) }

// newCatalogEnvOn builds an env over d (opened fresh when nil) whose requests
// carry editor user `name` and, when entidade != 0, a scope limited to that
// entidade (primary = that entidade). entidade == 0 ⇒ unscoped.
func newCatalogEnvOn(t *testing.T, d *database.DB, name string, entidade int64) *catalogEnv {
	t.Helper()
	if d == nil {
		var err error
		d, err = dbtest.Open(t)
		if err != nil {
			t.Fatalf("open db: %v", err)
		}
		t.Cleanup(func() { d.Close() })
	}

	u := &models.User{Username: name, DisplayName: name, Role: "editor", Email: name + "@example.com"}
	if err := store.NewUserRepo(d.SQL).Create(context.Background(), u); err != nil {
		t.Fatalf("create user: %v", err)
	}

	mux := newEcho()
	h := &apiCatalogHandlers{db: d}
	// No db on the registrar = no auth middleware (the outer middleware injects
	// a fixed editor user); production wires authenticated()/authedRole().
	h.registerRoutes(routeRegistrar{e: mux})
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := auth.WithUser(r.Context(), u)
		if entidade != 0 {
			ctx = store.WithScope(ctx, store.Scope{EntidadeIDs: []int64{entidade}, PrimaryEntidadeID: entidade})
		}
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
	srv := httptest.NewServer(wrapped)
	t.Cleanup(srv.Close)
	return &catalogEnv{t: t, d: d, server: srv, user: u}
}

func entidadeID(t *testing.T, d *database.DB, slug string) int64 {
	t.Helper()
	var id int64
	if err := d.SQL.QueryRow(`SELECT id FROM entidades WHERE slug = ?`, slug).Scan(&id); err != nil {
		t.Fatalf("entidade %s: %v", slug, err)
	}
	return id
}

func (e *catalogEnv) do(method, path, body string) *http.Response {
	e.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, _ := http.NewRequest(method, e.server.URL+path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("do %s %s: %v", method, path, err)
	}
	return resp
}

func (e *catalogEnv) uploadSpec(spec string) *http.Response {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("name", "Test API")
	fw, err := mw.CreateFormFile("spec", "spec.yaml")
	if err != nil {
		e.t.Fatalf("form file: %v", err)
	}
	io.Copy(fw, strings.NewReader(spec))
	mw.Close()

	req, _ := http.NewRequest(http.MethodPost, e.server.URL+"/api/api-catalog/import/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("upload: %v", err)
	}
	return resp
}

func TestCatalog_ImportListGetSpecFilter(t *testing.T) {
	e := newCatalogEnv(t)

	// Import via upload.
	resp := e.uploadSpec(testOpenAPI30)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload status = %d, body=%s", resp.StatusCode, readBody(resp))
	}
	created := decodeObj(t, resp)
	id := int64(created["id"].(float64))
	if created["external_url"] != "https://test.example.com" {
		t.Errorf("external_url = %v", created["external_url"])
	}

	// List.
	resp = e.do(http.MethodGet, "/api/api-catalog", "")
	arr := decodeArr(t, resp)
	if len(arr) != 1 || arr[0]["operation_count"].(float64) != 2 {
		t.Fatalf("list unexpected: %v", arr)
	}

	// Get with operations.
	resp = e.do(http.MethodGet, "/api/api-catalog/"+itoa(id), "")
	got := decodeObj(t, resp)
	ops := got["operations"].([]any)
	if len(ops) != 2 {
		t.Fatalf("operations = %d", len(ops))
	}

	// Spec endpoint returns valid JSON.
	resp = e.do(http.MethodGet, "/api/api-catalog/"+itoa(id)+"/spec", "")
	var spec map[string]any
	if err := json.Unmarshal([]byte(readBody(resp)), &spec); err != nil {
		t.Fatalf("spec not json: %v", err)
	}

	// Filter to a single operation.
	resp = e.do(http.MethodPost, "/api/api-catalog/"+itoa(id)+"/spec/filter",
		`{"mode":"operations","op_keys":["listThings"]}`)
	var filtered map[string]any
	if err := json.Unmarshal([]byte(readBody(resp)), &filtered); err != nil {
		t.Fatalf("filtered not json: %v", err)
	}
	paths := filtered["paths"].(map[string]any)
	if _, ok := paths["/things"]; !ok {
		t.Error("expected /things kept")
	}
	if _, ok := paths["/things/{id}"]; ok {
		t.Error("expected /things/{id} dropped")
	}

	// Delete.
	resp = e.do(http.MethodDelete, "/api/api-catalog/"+itoa(id), "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status = %d", resp.StatusCode)
	}
	resp = e.do(http.MethodGet, "/api/api-catalog/"+itoa(id), "")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("get after delete = %d, want 404", resp.StatusCode)
	}
}

func TestCatalog_ImportBadSpec(t *testing.T) {
	e := newCatalogEnv(t)
	resp := e.uploadSpec("not: a: valid: : spec")
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad spec status = %d, want 400 (body=%s)", resp.StatusCode, readBody(resp))
	}
}

func TestCatalog_ImportURL_SSRFBlocked(t *testing.T) {
	e := newCatalogEnv(t)
	resp := e.do(http.MethodPost, "/api/api-catalog/import/url",
		`{"name":"x","scope":"avulso","source_url":"http://127.0.0.1:9/openapi.json"}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("ssrf status = %d, want 400 (body=%s)", resp.StatusCode, readBody(resp))
	}
}

// TestCatalog_EntidadeScope: a scoped sga user imports with no explicit grants
// ⇒ creator defaults to sga, the row is visible to sga and invisible to sgp.
func TestCatalog_EntidadeScope(t *testing.T) {
	d, err := dbtest.Open(t)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	sgaID, sgpID := entidadeID(t, d, "sga"), entidadeID(t, d, "sgp")
	sga := newCatalogEnvOn(t, d, "sga-user", sgaID)
	sgp := newCatalogEnvOn(t, d, "sgp-user", sgpID)

	resp := sga.uploadSpec(testOpenAPI30)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload status = %d, body=%s", resp.StatusCode, readBody(resp))
	}
	created := decodeObj(t, resp)
	id := int64(created["id"].(float64))
	ents, _ := created["entidades"].(map[string]any)
	if ents == nil || ents["creator_entidade_id"] != float64(sgaID) {
		t.Errorf("entidades = %v, want creator %d", created["entidades"], sgaID)
	}

	if arr := decodeArr(t, sga.do(http.MethodGet, "/api/api-catalog", "")); len(arr) != 1 {
		t.Errorf("sga list = %d, want 1", len(arr))
	}
	if arr := decodeArr(t, sgp.do(http.MethodGet, "/api/api-catalog", "")); len(arr) != 0 {
		t.Errorf("sgp list = %d, want 0", len(arr))
	}
	if resp := sgp.do(http.MethodGet, "/api/api-catalog/"+itoa(id), ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("sgp get = %d, want 404", resp.StatusCode)
	}
	if resp := sga.do(http.MethodGet, "/api/api-catalog/"+itoa(id), ""); resp.StatusCode != http.StatusOK {
		t.Errorf("sga get = %d, want 200", resp.StatusCode)
	}
}

// --- helpers ---

func readBody(resp *http.Response) string {
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func decodeObj(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(readBody(resp)), &m); err != nil {
		t.Fatalf("decode obj: %v", err)
	}
	return m
}

// decodeArr unwraps the R4 list envelope {data:[...], meta:{...}}.
func decodeArr(t *testing.T, resp *http.Response) []map[string]any {
	t.Helper()
	var env struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(readBody(resp)), &env); err != nil {
		t.Fatalf("decode arr: %v", err)
	}
	return env.Data
}

func itoa(v int64) string { return strings.TrimSpace(strconv.FormatInt(v, 10)) }

// TestCatalog_LinksTrashAndSpecReplace covers the v95 surface: links set and
// cleared through PUT, the service_id list filter, 404 for a missing linked
// service or a delete/restore of nothing, trash + restore, and replacing the
// spec of an uploaded API.
func TestCatalog_LinksTrashAndSpecReplace(t *testing.T) {
	e := newCatalogEnv(t)
	ctx := context.Background()
	svc := &models.Service{Nickname: "api-servidores"}
	if err := store.NewServiceRepo(e.d.SQL).Create(ctx, svc); err != nil {
		t.Fatalf("service: %v", err)
	}
	created := decodeObj(t, e.uploadSpec(testOpenAPI30))
	id := itoa(int64(created["id"].(float64)))
	if links, ok := created["service_ids"].([]any); !ok || len(links) != 0 {
		t.Fatalf("new api service_ids = %v, want []", created["service_ids"])
	}

	body := `{"name":"Test API","service_ids":[` + itoa(svc.ID) + `],"project_ids":[]}`
	if resp := e.do(http.MethodPut, "/api/api-catalog/"+id, body); resp.StatusCode != http.StatusOK {
		t.Fatalf("update = %d %s", resp.StatusCode, readBody(resp))
	}
	if arr := decodeArr(t, e.do(http.MethodGet, "/api/api-catalog?service_id="+itoa(svc.ID), "")); len(arr) != 1 {
		t.Fatalf("by service = %d rows, want 1", len(arr))
	}
	if resp := e.do(http.MethodPut, "/api/api-catalog/"+id, `{"name":"Test API","service_ids":[999999]}`); resp.StatusCode != http.StatusNotFound {
		t.Errorf("link to missing service = %d, want 404", resp.StatusCode)
	}
	// Omitting service_ids keeps the link.
	if resp := e.do(http.MethodPut, "/api/api-catalog/"+id, `{"name":"Renamed"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("rename = %d", resp.StatusCode)
	}
	got := decodeObj(t, e.do(http.MethodGet, "/api/api-catalog/"+id, ""))
	if links := got["service_ids"].([]any); len(links) != 1 {
		t.Errorf("rename dropped the service link: %v", links)
	}

	// Replace the spec with a one-operation document.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("spec", "spec.yaml")
	io.WriteString(fw, "openapi: 3.0.1\ninfo: {title: Test API, version: 2.0.0}\npaths:\n  /only:\n    get: {operationId: only}\n")
	mw.Close()
	req, _ := http.NewRequest(http.MethodPost, e.server.URL+"/api/api-catalog/"+id+"/spec", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("replace spec: %v %d", err, resp.StatusCode)
	}
	replaced := decodeObj(t, resp)
	if replaced["operation_count"].(float64) != 1 || replaced["version_label"] != "2.0.0" {
		t.Errorf("replaced spec = ops %v version %v", replaced["operation_count"], replaced["version_label"])
	}

	if resp := e.do(http.MethodDelete, "/api/api-catalog/999999", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("delete missing = %d, want 404", resp.StatusCode)
	}
	if resp := e.do(http.MethodDelete, "/api/api-catalog/"+id, ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete = %d", resp.StatusCode)
	}
	if arr := decodeArr(t, e.do(http.MethodGet, "/api/api-catalog/trash", "")); len(arr) != 1 {
		t.Fatalf("trash = %d rows, want 1", len(arr))
	}
	if resp := e.do(http.MethodPost, "/api/api-catalog/"+id+"/restore", ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("restore = %d", resp.StatusCode)
	}
	if resp := e.do(http.MethodPost, "/api/api-catalog/"+id+"/restore", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("restore of a live api = %d, want 404", resp.StatusCode)
	}
	if arr := decodeArr(t, e.do(http.MethodGet, "/api/api-catalog?service_id="+itoa(svc.ID), "")); len(arr) != 1 {
		t.Errorf("restored api lost its link")
	}
}

// TestCatalog_ExtraURLs covers v100: extra addresses set at upload (form field
// "urls", JSON), returned in order on detail and list rows, kept when a PUT
// omits them, cleared with [], and validated (scheme, count).
func TestCatalog_ExtraURLs(t *testing.T) {
	e := newCatalogEnv(t)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("name", "Gateway API")
	_ = mw.WriteField("base_url", "http://gw.example/datalakehouse/x")
	_ = mw.WriteField("urls", `[{"label":"Origem","url":" http://origin.example "},{"label":"","url":""},{"label":"Dup","url":"http://origin.example"},{"label":"Docs","url":"https://docs.example"}]`)
	fw, _ := mw.CreateFormFile("spec", "spec.yaml")
	io.WriteString(fw, testOpenAPI30)
	mw.Close()
	req, _ := http.NewRequest(http.MethodPost, e.server.URL+"/api/api-catalog/import/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload: %v %d %s", err, resp.StatusCode, readBody(resp))
	}
	created := decodeObj(t, resp)
	id := itoa(int64(created["id"].(float64)))
	urls := func(m map[string]any) string {
		b, _ := json.Marshal(m["urls"])
		return string(b)
	}
	// Trimmed, blank row dropped, duplicate URL dropped, order kept.
	want := `[{"label":"Origem","url":"http://origin.example"},{"label":"Docs","url":"https://docs.example"}]`
	if got := urls(created); got != want {
		t.Fatalf("created urls = %s, want %s", got, want)
	}
	if rows := decodeArr(t, e.do(http.MethodGet, "/api/api-catalog", "")); len(rows) != 1 || urls(rows[0]) != want {
		t.Errorf("list row urls = %v", rows)
	}
	// Omitted → kept.
	if resp := e.do(http.MethodPut, "/api/api-catalog/"+id, `{"name":"Gateway API"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("rename = %d", resp.StatusCode)
	}
	if got := urls(decodeObj(t, e.do(http.MethodGet, "/api/api-catalog/"+id, ""))); got != want {
		t.Errorf("rename changed urls: %s", got)
	}
	// Replaced, then validated.
	if resp := e.do(http.MethodPut, "/api/api-catalog/"+id, `{"name":"Gateway API","urls":[{"label":"Gateway","url":"http://gw.example"}]}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("replace = %d", resp.StatusCode)
	}
	if resp := e.do(http.MethodPut, "/api/api-catalog/"+id, `{"name":"Gateway API","urls":[{"label":"X","url":"ftp://x"}]}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("ftp url = %d, want 400", resp.StatusCode)
	}
	many := make([]string, 11)
	for i := range many {
		many[i] = fmt.Sprintf(`{"label":"u%d","url":"http://h%d.example"}`, i, i)
	}
	if resp := e.do(http.MethodPut, "/api/api-catalog/"+id, `{"name":"Gateway API","urls":[`+strings.Join(many, ",")+`]}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("11 urls = %d, want 400", resp.StatusCode)
	}
	if got := urls(decodeObj(t, e.do(http.MethodGet, "/api/api-catalog/"+id, ""))); got != `[{"label":"Gateway","url":"http://gw.example"}]` {
		t.Errorf("after rejected updates urls = %s", got)
	}
	// [] → cleared.
	if resp := e.do(http.MethodPut, "/api/api-catalog/"+id, `{"name":"Gateway API","urls":[]}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("clear = %d", resp.StatusCode)
	}
	if got := urls(decodeObj(t, e.do(http.MethodGet, "/api/api-catalog/"+id, ""))); got != `[]` {
		t.Errorf("cleared urls = %s, want []", got)
	}
}

// source_url (where a refetch reads the spec) is editable: an API whose origin moved
// (old sslip name removed) keeps refetching. Omitted keeps it; it must be http(s).
func TestCatalog_UpdateSourceURL(t *testing.T) {
	e := newCatalogEnv(t)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("name", "Origem movida")
	fw, _ := mw.CreateFormFile("spec", "spec.yaml")
	io.WriteString(fw, testOpenAPI30)
	mw.Close()
	req, _ := http.NewRequest(http.MethodPost, e.server.URL+"/api/api-catalog/import/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload: %v %d %s", err, resp.StatusCode, readBody(resp))
	}
	id := itoa(int64(decodeObj(t, resp)["id"].(float64)))
	get := func() map[string]any { return decodeObj(t, e.do(http.MethodGet, "/api/api-catalog/"+id, "")) }

	if resp := e.do(http.MethodPut, "/api/api-catalog/"+id, `{"source_url":" http://10.0.122.91:8001/openapi.json "}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("set source_url = %d %s", resp.StatusCode, readBody(resp))
	}
	if a := get(); a["source_url"] != "http://10.0.122.91:8001/openapi.json" {
		t.Errorf("source_url = %v", a["source_url"])
	}
	e.do(http.MethodPut, "/api/api-catalog/"+id, `{"description":"outra"}`)
	if a := get(); a["source_url"] != "http://10.0.122.91:8001/openapi.json" {
		t.Errorf("source_url lost on a partial update: %v", a["source_url"])
	}
	if resp := e.do(http.MethodPut, "/api/api-catalog/"+id, `{"source_url":"ftp://x/openapi.json"}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("ftp source_url = %d, want 400", resp.StatusCode)
	}
}

func TestCatalog_UpdateIsPartial(t *testing.T) {
	e := newCatalogEnv(t)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("name", "Parcial")
	_ = mw.WriteField("description", "descrição original")
	_ = mw.WriteField("base_url", "http://gw.example/x")
	fw, _ := mw.CreateFormFile("spec", "spec.yaml")
	io.WriteString(fw, testOpenAPI30)
	mw.Close()
	req, _ := http.NewRequest(http.MethodPost, e.server.URL+"/api/api-catalog/import/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload: %v %d %s", err, resp.StatusCode, readBody(resp))
	}
	id := itoa(int64(decodeObj(t, resp)["id"].(float64)))
	get := func() map[string]any { return decodeObj(t, e.do(http.MethodGet, "/api/api-catalog/"+id, "")) }

	// Só a descrição: nome e base_url ficam (antes viravam vazio / "name is required").
	if resp := e.do(http.MethodPut, "/api/api-catalog/"+id, `{"description":"nova"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("partial update = %d %s", resp.StatusCode, readBody(resp))
	}
	if a := get(); a["name"] != "Parcial" || a["description"] != "nova" || a["base_url"] != "http://gw.example/x" {
		t.Errorf("after partial update: name=%v description=%v base_url=%v", a["name"], a["description"], a["base_url"])
	}
	// Casos de uso: gravados, e mantidos por um PUT que não os envia.
	if resp := e.do(http.MethodPut, "/api/api-catalog/"+id, `{"use_cases":"- Gestor lê a folha"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("use_cases update = %d %s", resp.StatusCode, readBody(resp))
	}
	e.do(http.MethodPut, "/api/api-catalog/"+id, `{"description":"outra"}`)
	if a := get(); a["use_cases"] != "- Gestor lê a folha" || a["description"] != "outra" {
		t.Errorf("use_cases after partial update: %v (description %v)", a["use_cases"], a["description"])
	}
	// Enviado vazio limpa; nome vazio continua proibido.
	if resp := e.do(http.MethodPut, "/api/api-catalog/"+id, `{"base_url":""}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("clear base_url = %d", resp.StatusCode)
	}
	if a := get(); a["base_url"] != nil && a["base_url"] != "" {
		t.Errorf("base_url not cleared: %v", a["base_url"])
	}
	if resp := e.do(http.MethodPut, "/api/api-catalog/"+id, `{"name":"  "}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("blank name = %d, want 400", resp.StatusCode)
	}
}

// An API without an OpenAPI spec (externa, SOAP…): registered by hand, with
// its origin, provider and the services that consume it; a spec uploaded
// later turns it into an upload. Origin is validated; consumers are kept by
// a PUT that omits them.
func TestCatalog_ManualKindAndConsumers(t *testing.T) {
	e := newCatalogEnv(t)
	ctx := context.Background()
	svc := &models.Service{Nickname: "visualizador-api"}
	if err := store.NewServiceRepo(e.d.SQL).Create(ctx, svc); err != nil {
		t.Fatalf("service: %v", err)
	}
	if resp := e.do(http.MethodPost, "/api/api-catalog", `{"description":"sem nome"}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("manual without name = %d, want 400", resp.StatusCode)
	}
	if resp := e.do(http.MethodPost, "/api/api-catalog", `{"name":"X","origem":"nossa"}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad origem = %d, want 400", resp.StatusCode)
	}
	resp := e.do(http.MethodPost, "/api/api-catalog", `{"name":"SEI (nativa)","origem":"externa","fornecedor":"ATI-PI",
		"docs_url":"https://sei.pi.gov.br/docs","use_cases":"- Visualizador lê processos","consumer_service_ids":[`+itoa(svc.ID)+`]}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("manual create = %d %s", resp.StatusCode, readBody(resp))
	}
	a := decodeObj(t, resp)
	id := itoa(int64(a["id"].(float64)))
	if a["source_type"] != "manual" || a["origem"] != "externa" || a["fornecedor"] != "ATI-PI" || a["operation_count"] != float64(0) ||
		a["use_cases"] != "- Visualizador lê processos" {
		t.Errorf("manual api = %+v", a)
	}
	if c := a["consumer_service_ids"].([]any); len(c) != 1 || a["service_ids"].([]any) == nil || len(a["service_ids"].([]any)) != 0 {
		t.Errorf("consumers=%v servers=%v, want [svc] / []", a["consumer_service_ids"], a["service_ids"])
	}
	// Partial PUT keeps origem, fornecedor and consumers; a bad origem is refused.
	e.do(http.MethodPut, "/api/api-catalog/"+id, `{"description":"nova"}`)
	got := decodeObj(t, e.do(http.MethodGet, "/api/api-catalog/"+id, ""))
	if got["origem"] != "externa" || got["fornecedor"] != "ATI-PI" || len(got["consumer_service_ids"].([]any)) != 1 {
		t.Errorf("after partial PUT: origem=%v fornecedor=%v consumers=%v", got["origem"], got["fornecedor"], got["consumer_service_ids"])
	}
	if resp := e.do(http.MethodPut, "/api/api-catalog/"+id, `{"origem":"x"}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("PUT bad origem = %d, want 400", resp.StatusCode)
	}
	// A spec uploaded later makes it an upload with operations.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("spec", "spec.yaml")
	io.WriteString(fw, testOpenAPI30)
	mw.Close()
	req, _ := http.NewRequest(http.MethodPost, e.server.URL+"/api/api-catalog/"+id+"/spec", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("spec upload: %v %d", err, resp.StatusCode)
	}
	got = decodeObj(t, e.do(http.MethodGet, "/api/api-catalog/"+id, ""))
	if got["source_type"] != "upload" || got["operation_count"].(float64) == 0 {
		t.Errorf("after spec upload: source_type=%v operation_count=%v", got["source_type"], got["operation_count"])
	}
}
