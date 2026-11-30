package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// echoServer answers with what it received, so a pre-request script's edit can
// be checked on the wire rather than in memory.
func echoServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		answer, _ := json.Marshal(map[string]string{
			"method": r.Method,
			"path":   r.URL.Path,
			"token":  r.Header.Get("X-Token"),
			"body":   string(body),
		})
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Server", "echo")
		_, _ = w.Write(answer)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestAPreScriptEditsTheRequestOnTheWire(t *testing.T) {
	server := echoServer(t)
	response, err := Do(context.Background(), Request{
		Method: "get",
		URL:    server.URL + "/before",
		Script: &ScriptSpec{
			Pre: `pm.request.method = "POST";
pm.request.url = pm.request.url.replace("/before", "/after");
pm.request.headers.add({ key: "X-Token", value: "from-script" });
pm.request.body = "hello";`,
			Variables: map[string]string{"base": "x"},
		},
	})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	var seen map[string]string
	if err := json.Unmarshal([]byte(response.Body), &seen); err != nil {
		t.Fatalf("echo body: %v", err)
	}
	if seen["method"] != "POST" || seen["path"] != "/after" ||
		seen["token"] != "from-script" || seen["body"] != "hello" {
		t.Fatalf("script edits did not reach the wire: %v", seen)
	}
	if response.Script == nil || response.Script.Pre == nil || !response.Script.Pre.Changed {
		t.Fatalf("the change was not reported: %+v", response.Script)
	}
}

func TestAPostScriptReadsTheResponseAndSetsVariables(t *testing.T) {
	server := echoServer(t)
	response, err := Do(context.Background(), Request{
		Method: "GET",
		URL:    server.URL + "/echo",
		Script: &ScriptSpec{
			Post: `console.log("status", pm.response.code);
pm.environment.set("token", pm.response.headers.get("X-Server"));
pm.environment.set("status", String(pm.response.code));
pm.test("状态是 200", function () {
  pm.expect(pm.response.code).to.equal(200);
});
pm.test("响应体带 path", function () {
  pm.expect(pm.response.json()).to.have.property("path", "/echo");
});`,
		},
	})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if response.Script == nil || response.Script.Post == nil {
		t.Fatalf("no post result: %+v", response.Script)
	}
	post := response.Script.Post
	if post.Error != "" {
		t.Fatalf("post script failed: %s", post.Error)
	}
	if len(post.Tests) != 2 || !post.Tests[0].Passed || !post.Tests[1].Passed {
		t.Fatalf("tests: %+v", post.Tests)
	}
	if len(post.Logs) != 1 || !strings.Contains(post.Logs[0], "200") {
		t.Fatalf("logs: %v", post.Logs)
	}
	if response.Script.Variables["token"] != "echo" ||
		response.Script.Variables["status"] != "200" {
		t.Fatalf("variables: %v", response.Script.Variables)
	}
}

func TestAFailedCheckIsReportedWithItsMessage(t *testing.T) {
	server := echoServer(t)
	response, err := Do(context.Background(), Request{
		Method: "GET",
		URL:    server.URL + "/echo",
		Script: &ScriptSpec{Post: `pm.test("状态是 404", function () {
  pm.expect(pm.response.code).to.equal(404);
});`},
	})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	tests := response.Script.Post.Tests
	if len(tests) != 1 || tests[0].Passed || tests[0].Name != "状态是 404" {
		t.Fatalf("tests: %+v", tests)
	}
	if !strings.Contains(tests[0].Message, "404") {
		t.Fatalf("message does not name the expectation: %q", tests[0].Message)
	}
}

func TestASyntaxErrorStopsTheSendAndSaysWhere(t *testing.T) {
	server := echoServer(t)
	_, err := Do(context.Background(), Request{
		Method: "GET",
		URL:    server.URL + "/echo",
		Script: &ScriptSpec{Pre: "var ok = 1;\nvar broken = ;"},
	})
	if err == nil {
		t.Fatal("a broken pre-request script still sent the request")
	}
	message := err.Error()
	if !strings.Contains(message, "前置脚本") || !strings.Contains(message, "第 2 行") {
		t.Fatalf("error does not name the script and line: %q", message)
	}
}

func TestAScriptThatNeverEndsIsInterrupted(t *testing.T) {
	started := time.Now()
	_, err := Do(context.Background(), Request{
		Method: "GET",
		URL:    "http://127.0.0.1:1/never",
		Script: &ScriptSpec{Pre: "while (true) {}"},
	})
	if err == nil {
		t.Fatal("an endless script was allowed to finish")
	}
	if elapsed := time.Since(started); elapsed > MaxScriptMs*time.Millisecond*3 {
		t.Fatalf("the interrupt took %v", elapsed)
	}
	if !strings.Contains(err.Error(), "前置脚本") {
		t.Fatalf("error does not name the script: %q", err.Error())
	}
}

func TestTheSandboxHasNoAmbientAuthority(t *testing.T) {
	server := echoServer(t)
	response, err := Do(context.Background(), Request{
		Method: "GET",
		URL:    server.URL + "/echo",
		Script: &ScriptSpec{Post: `pm.test("没有本机能力", function () {
  pm.expect(typeof require).to.equal("undefined");
  pm.expect(typeof process).to.equal("undefined");
  pm.expect(typeof fetch).to.equal("undefined");
  pm.expect(typeof XMLHttpRequest).to.equal("undefined");
});`},
	})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if tests := response.Script.Post.Tests; len(tests) != 1 || !tests[0].Passed {
		t.Fatalf("tests: %+v", tests)
	}
}

func TestCheckScriptNamesThePositionWithoutRunning(t *testing.T) {
	if err := CheckScript("pm.environment.set('a', 'b');", "pre"); err != nil {
		t.Fatalf("a valid script was refused: %v", err)
	}
	err := CheckScript("var x = 1;\nif (", "post")
	if err == nil {
		t.Fatal("a broken script passed the check")
	}
	if !strings.Contains(err.Error(), "后置脚本") || !strings.Contains(err.Error(), "第 2 行") {
		t.Fatalf("check message: %q", err.Error())
	}
	if err := CheckScript(strings.Repeat("a", MaxScriptBytes+1), "pre"); err == nil ||
		!strings.Contains(err.Error(), "16 KiB") {
		t.Fatalf("an oversize script was not refused: %v", err)
	}
}

func TestAScriptCannotBypassTheRequestLimits(t *testing.T) {
	server := echoServer(t)
	_, err := Do(context.Background(), Request{
		Method: "GET",
		URL:    server.URL + "/echo",
		Script: &ScriptSpec{Pre: `pm.request.url = "file:///etc/passwd";`},
	})
	if err == nil || !strings.Contains(err.Error(), "http") {
		t.Fatalf("a script reached outside http/https: %v", err)
	}
}
