package cli_test

import (
	"encoding/json"
	"github.com/mrothroc/mailpipe/pkg/graph"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func attentionFixture(t *testing.T) *env {
	t.Helper()
	e := digestEnv(t)
	input := `{"internet_message_id":"<g1@example.org>","sender":"info@campaign.example.org","stage":"watch","provenance":"fixture","at":"2030-01-01T00:00:00Z","attention":[{"key":"legal","reason":"A formal response is needed","requested_action":"Review the original notice","evidence":"Respond by 2031-06-20","deadline_text":"Respond by 2031-06-20","deadline":"2031-06-20","uncertainty":"Sender is unverified"}]}`
	code, _, err := e.run("import-verdicts", writeFile(t, input+"\n"))
	if code != 0 {
		t.Fatal(err)
	}
	return e
}
func TestAttentionQueueAndDigestSurviveScanWindow(t *testing.T) {
	e := attentionFixture(t)
	code, out, err := e.run("attention", "list", "--json")
	if code != 0 || !strings.Contains(out, "A formal response is needed") {
		t.Fatalf("%d %s %s", code, out, err)
	}
	code, out, err = e.run("digest", "--since", "2030-01-01", "--json")
	if code != 0 || !strings.Contains(out, "\"n\":1") || !strings.Contains(out, "attention") || !strings.Contains(out, "\"decision\":\"keep\"") {
		t.Fatalf("%d %s %s", code, out, err)
	}
	if code, _, err = e.run("attention", "acknowledge", "1", "--reason", "Reviewing notice"); code != 0 {
		t.Fatal(err)
	}
	if code, _, err = e.run("plan", "create"); code != 0 {
		t.Fatal(err)
	}
	_, out, _ = e.run("plan", "show", "1")
	if strings.Contains(out, "Chip in") {
		t.Fatal("protected mail was planned", out)
	}
	if code, _, err = e.run("attention", "resolve", "1", "--reason", "Response filed"); code != 0 {
		t.Fatal(err)
	}
	_, out, _ = e.run("attention", "list", "--all", "--json")
	if !strings.Contains(out, "resolved") {
		t.Fatal(out)
	}
	_, out, _ = e.run("attention", "show", "1", "--json")
	if !strings.Contains(out, "Response filed") {
		t.Fatal("missing audit", out)
	}
}
func TestAttentionBlocksOldPlanAndSenderRule(t *testing.T) {
	e := digestEnv(t)
	e.run("plan", "create")
	input := `{"internet_message_id":"<g1@example.org>","sender":"info@campaign.example.org","stage":"watch","provenance":"fixture","at":"2030-01-01T00:00:00Z","attention":[{"key":"legal","reason":"Review notice","requested_action":"Read","evidence":"Formal notice"}]}`
	if code, _, err := e.run("import-verdicts", writeFile(t, input+"\n")); code != 0 {
		t.Fatal(err)
	}
	code, out, err := e.run("apply", "1", "--execute")
	if code != 0 || len(e.graph.moved) != 0 || !strings.Contains(out, "skipped") {
		t.Fatalf("%d %s %s moved=%v", code, out, err, e.graph.moved)
	}
	e.stagesConfigWithPolicy("http://unused", `{"block_senders":["info@campaign.example.org"]}`)
	code, out, err = e.run("rules", "senders", "--json")
	if code != 0 || !strings.Contains(out, "unresolved_attention") || !strings.Contains(out, "exclude") {
		t.Fatalf("%d %s %s", code, out, err)
	}
}
func TestAttentionClassificationCoverage(t *testing.T) {
	e := newEnv(t)
	e.graph.pages["/me/mailFolders/inbox/messages/delta"] = []graph.Page{{Value: []json.RawMessage{msg("g1", "notice@example.org", "Required response", "2030-01-01T00:00:00Z")}, DeltaLink: "d"}}
	e.stagesConfigWithPolicy("http://unused", `{"block_senders":["notice@example.org"]}`)
	// Add an enabled attention stage without running it: deletion must stop.
	e.graph.totals["inbox"] = 1
	path := os.Getenv("MAILPIPE_STAGES")
	data, _ := os.ReadFile(path)
	var cfg map[string]any
	json.Unmarshal(data, &cfg)
	cfg["stages"] = append(cfg["stages"].([]any), map[string]any{"name": "watch", "type": "attention"})
	data, _ = json.Marshal(cfg)
	os.WriteFile(path, data, 0600)
	if code, _, err := e.run("sync"); code != 0 {
		t.Fatal(err)
	}
	code, out, err := e.run("plan", "create")
	if code == 0 || !strings.Contains(err, "attention assessment incomplete") {
		t.Fatalf("%d %s %s", code, out, err)
	}
	_, _, err = e.run("digest")
	if !strings.Contains(err, "unassessed") {
		t.Fatal("missing coverage", err)
	}
}

func TestAttentionStageEvaluatesKeptMailAndPersistsFindings(t *testing.T) {
	e := digestEnv(t)
	e.secrets = map[string]string{"mailpipe-openrouter/default": "invented-test-key"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Questions map[string]any }
		json.NewDecoder(r.Body).Decode(&req)
		answers := map[string]any{}
		for key := range req.Questions {
			score := .01
			if key == "legal" {
				score = .99
			}
			answers[key] = map[string]float64{"noul": score}
		}
		json.NewEncoder(w).Encode(map[string]any{"answers": answers, "usage": map[string]float64{"cost": .001}})
	}))
	defer server.Close()
	path := os.Getenv("MAILPIPE_STAGES")
	data, _ := os.ReadFile(path)
	var cfg map[string]any
	json.Unmarshal(data, &cfg)
	cfg["stages"] = append(cfg["stages"].([]any), map[string]any{"name": "watch", "type": "attention", "url": server.URL})
	data, _ = json.Marshal(cfg)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	e.graph.body = "Formal claim notice.\nRespond by 2031-06-20."
	code, out, err := e.run("run", "watch", "--max-cost-usd", "0.05")
	if code != 0 {
		t.Fatalf("%d %s %s", code, out, err)
	}
	code, out, err = e.run("attention", "list", "--json")
	if code != 0 || strings.Count(strings.TrimSpace(out), "\n") != 1 || !strings.Contains(out, "\"n\":2") {
		t.Fatalf("kept mail skipped %d %s %s", code, out, err)
	}
	if code, _, err = e.run("attention", "dismiss", "1", "--reason", "Not applicable"); code != 0 {
		t.Fatal(err)
	}
	if code, _, err = e.run("run", "watch", "--rerun", "--max-cost-usd", "0.05"); code != 0 {
		t.Fatal(err)
	}
	_, out, _ = e.run("attention", "list", "--all", "--json")
	if strings.Count(strings.TrimSpace(out), "\n") != 1 || !strings.Contains(out, "dismissed") {
		t.Fatal("rerun lost owner decision or duplicated findings", out)
	}
}

func TestAttentionDigestWhenMailboxIsEmpty(t *testing.T) {
	e := attentionFixture(t)
	for folder := range e.graph.totals {
		e.graph.totals[folder] = 0
		e.graph.pages["/me/mailFolders/"+folder+"/messages/delta"] = []graph.Page{{DeltaLink: "empty-" + folder}}
	}
	if code, _, err := e.run("sync", "--full"); code != 0 {
		t.Fatal(err)
	}
	code, out, err := e.run("digest", "--json")
	if code != 0 || !strings.Contains(out, "A formal response is needed") {
		t.Fatalf("lost outstanding obligation: %d %s %s", code, out, err)
	}
}
