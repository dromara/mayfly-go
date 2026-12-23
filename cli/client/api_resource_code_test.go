package client

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func writeEnvelope(w http.ResponseWriter, data interface{}) {
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"code": 200,
		"msg":  "success",
		"data": data,
	})
}

func TestListResourcesPagination(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/resources" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("type"); got != "1" {
			t.Fatalf("type = %q, want 1", got)
		}
		if got := r.URL.Query().Get("pageSize"); got != "200" {
			t.Fatalf("pageSize = %q, want 200", got)
		}
		pageNum := r.URL.Query().Get("pageNum")
		if pageNum == "1" {
			items := make([]map[string]interface{}, 0, allPagesPageSize)
			for i := 0; i < allPagesPageSize; i++ {
				items = append(items, map[string]interface{}{"code": "mc-1", "name": "m1"})
			}
			writeEnvelope(w, map[string]interface{}{"list": items, "total": allPagesPageSize + 1, "pageNum": 1, "pageSize": allPagesPageSize})
			return
		}
		if pageNum == "2" {
			writeEnvelope(w, map[string]interface{}{"list": []map[string]interface{}{{"code": "mc-2"}}, "total": allPagesPageSize + 1, "pageNum": 2, "pageSize": allPagesPageSize})
			return
		}
		t.Fatalf("unexpected pageNum: %s", pageNum)
	}))
	defer server.Close()

	c := NewApiClient(server.URL, "tok")
	res, err := c.ListResources(ResourceTypeMachine)
	if err != nil {
		t.Fatalf("ListResources error: %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
	if len(res.List) != allPagesPageSize+1 {
		t.Fatalf("len(list) = %d, want %d", len(res.List), allPagesPageSize+1)
	}
	if res.List[allPagesPageSize]["code"] != "mc-2" {
		t.Fatalf("last code = %v", res.List[allPagesPageSize]["code"])
	}
}

func TestListMachinesUsesUnifiedResourceType(t *testing.T) {
	var gotType string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotType = r.URL.Query().Get("type")
		writeEnvelope(w, map[string]interface{}{"list": []map[string]interface{}{}, "total": 0})
	}))
	defer server.Close()

	c := NewApiClient(server.URL, "tok")
	if _, err := c.ListMachines(); err != nil {
		t.Fatal(err)
	}
	if gotType != "1" {
		t.Fatalf("type = %q, want 1", gotType)
	}
}

func TestMachineOpsUseCode(t *testing.T) {
	var paths []string
	var bodies []map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		if r.Body != nil {
			b, _ := io.ReadAll(r.Body)
			if len(b) > 0 {
				var m map[string]interface{}
				_ = json.Unmarshal(b, &m)
				bodies = append(bodies, m)
			}
		}
		writeEnvelope(w, map[string]interface{}{})
	}))
	defer server.Close()

	c := NewApiClient(server.URL, "tok")
	if _, err := c.GetMachineStats("mc-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.RunMachineCmd("mc-1", "cert1", "ls -la"); err != nil {
		t.Fatal(err)
	}
	if err := c.KillProcess("mc-1", 42); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"GET /api/machines/mc-1/stats",
		"POST /api/machines/mc-1/cert1/run-cmd",
		"DELETE /api/machines/mc-1/process",
	}
	if len(paths) != len(want) {
		t.Fatalf("paths = %v, want %v", paths, want)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Fatalf("paths[%d] = %q, want %q", i, paths[i], want[i])
		}
	}
	if len(bodies) != 1 || bodies[0]["cmd"] != "ls -la" {
		t.Fatalf("run-cmd body = %v", bodies)
	}
}

func TestFileOpsUseCodeQueryAndBody(t *testing.T) {
	var query map[string]string
	var writeBody map[string]interface{}
	var writePath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/machines/mc-1/files/0/read-dir":
			q := r.URL.Query()
			query = map[string]string{
				"machineCode":  q.Get("machineCode"),
				"variant":      q.Get("variant"),
				"authCertName": q.Get("authCertName"),
				"path":         q.Get("path"),
			}
			writeEnvelope(w, []interface{}{})
		case "/api/machines/mc-1/files/0/write":
			writePath = r.URL.Path
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &writeBody)
			writeEnvelope(w, nil)
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer server.Close()

	c := NewApiClient(server.URL, "tok")
	if _, err := c.ListDir("mc-1", "cert1", "/etc/nginx"); err != nil {
		t.Fatal(err)
	}
	if query["machineCode"] != "mc-1" || query["variant"] != "ssh" || query["authCertName"] != "cert1" || query["path"] != "/etc/nginx" {
		t.Fatalf("query = %v", query)
	}
	if _, ok := query["machineId"]; ok {
		t.Fatal("legacy machineId must not be sent")
	}

	if err := c.WriteRemoteFile("mc-1", "cert1", "/tmp/a.txt", "hi"); err != nil {
		t.Fatal(err)
	}
	if writePath != "/api/machines/mc-1/files/0/write" {
		t.Fatalf("writePath = %q", writePath)
	}
	if writeBody["machineCode"] != "mc-1" || writeBody["variant"] != "ssh" || writeBody["authCertName"] != "cert1" {
		t.Fatalf("writeBody = %v", writeBody)
	}
	if _, ok := writeBody["machineId"]; ok {
		t.Fatal("legacy machineId must not be sent in body")
	}
	if _, ok := writeBody["protocol"]; ok {
		t.Fatal("legacy protocol must not be sent in body")
	}
}

func TestDbOpsUseCode(t *testing.T) {
	var paths []string
	var bodies []map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		if r.Body != nil {
			b, _ := io.ReadAll(r.Body)
			if len(b) > 0 {
				var m map[string]interface{}
				_ = json.Unmarshal(b, &m)
				bodies = append(bodies, m)
			}
		}
		if r.URL.Path == "/api/dbs" {
			writeEnvelope(w, map[string]interface{}{
				"list":  []map[string]interface{}{{"code": "dc-1", "name": "db1", "authCertName": "cert1"}},
				"total": 1,
			})
			return
		}
		writeEnvelope(w, map[string]interface{}{})
	}))
	defer server.Close()

	c := NewApiClient(server.URL, "012345678901234567890123456789012345")
	if _, err := c.FindDbByCode("dc-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ExecSql("dc-1", "mydb", "SELECT 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetTableInfos("dc-1", "mydb"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetColumnMetadata("dc-1", "mydb", "users"); err != nil {
		t.Fatal(err)
	}

	wantPaths := []string{
		"/api/dbs?code=dc-1&pageNum=1&pageSize=10",
		"/api/dbs/dc-1/exec-sql?",
		"/api/dbs/dc-1/t-infos?db=mydb",
		"/api/dbs/dc-1/c-metadata?db=mydb&tableName=users",
	}
	if len(paths) != len(wantPaths) {
		t.Fatalf("paths = %v, want %v", paths, wantPaths)
	}
	for i := range wantPaths {
		if paths[i] != wantPaths[i] {
			t.Fatalf("paths[%d] = %q, want %q", i, paths[i], wantPaths[i])
		}
	}
	// exec-sql body 不应携带数字 id
	if len(bodies) != 1 {
		t.Fatalf("bodies = %v", bodies)
	}
	if _, ok := bodies[0]["id"]; ok {
		t.Fatal("exec-sql body must not contain id")
	}
	if bodies[0]["db"] != "mydb" || bodies[0]["sql"] == "" {
		t.Fatalf("exec-sql body = %v", bodies[0])
	}
}

func TestRedisOpsUseCode(t *testing.T) {
	var paths []string
	var body map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &body)
		}
		writeEnvelope(w, map[string]interface{}{})
	}))
	defer server.Close()

	c := NewApiClient(server.URL, "tok")
	if _, err := c.ExecRedisCmd("rc-1", 2, "SET k v"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetKeyMeta("rc-1", 2, "k"); err != nil {
		t.Fatal(err)
	}
	want := []string{"POST /api/redis/rc-1/2/run-cmd", "GET /api/redis/rc-1/2/key-meta"}
	if len(paths) != 2 || paths[0] != want[0] || paths[1] != want[1] {
		t.Fatalf("paths = %v, want %v", paths, want)
	}
	if _, ok := body["id"]; ok {
		t.Fatal("run-cmd body must not contain id")
	}
	if body["db"] != float64(2) {
		t.Fatalf("run-cmd db = %v", body["db"])
	}
	args, ok := body["cmd"].([]interface{})
	if !ok || len(args) != 3 || args[0] != "SET" || args[1] != "k" || args[2] != "v" {
		t.Fatalf("run-cmd cmd = %v", body["cmd"])
	}
}

func TestMongoOpsUseCode(t *testing.T) {
	var paths []string
	var queryBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/query") {
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &queryBody)
		}
		writeEnvelope(w, map[string]interface{}{})
	}))
	defer server.Close()

	c := NewApiClient(server.URL, "tok")
	if _, err := c.GetMongoCollections("mgo-1", "db1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.MongoFind("mgo-1", "db1", "users", map[string]interface{}{"a": 1}, 10, 0); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"GET /api/mongos/mgo-1/databases/db1/collections",
		"POST /api/mongos/mgo-1/query",
	}
	if len(paths) != 2 || paths[0] != want[0] || paths[1] != want[1] {
		t.Fatalf("paths = %v, want %v", paths, want)
	}
	if queryBody["collection"] != "users" || queryBody["withCount"] != true {
		t.Fatalf("query body = %v", queryBody)
	}
	if _, ok := queryBody["id"]; ok {
		t.Fatal("mongo query body must not contain id")
	}
}

func TestListDbsPagination(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/dbs" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if r.URL.Query().Get("pageNum") == "1" {
			items := make([]map[string]interface{}, 0, 200)
			for i := 0; i < 200; i++ {
				items = append(items, map[string]interface{}{"code": "dc-1"})
			}
			writeEnvelope(w, map[string]interface{}{"list": items, "total": 201})
			return
		}
		writeEnvelope(w, map[string]interface{}{"list": []map[string]interface{}{{"code": "dc-2"}}, "total": 201})
	}))
	defer server.Close()

	c := NewApiClient(server.URL, "tok")
	res, err := c.ListDbs()
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(res.List) != 201 {
		t.Fatalf("calls = %d, len = %d", calls, len(res.List))
	}
}
