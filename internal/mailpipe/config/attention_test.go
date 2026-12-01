package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAttentionExampleAndSenderCacheRejection(t *testing.T) {
	c, e := LoadStages("../../../examples/attention.stages.example.json")
	if e != nil {
		t.Fatal(e)
	}
	if len(c.Stages) != 1 || len(c.Stages[0].Questions) == 0 || c.Stages[0].MaxInputBytes == 0 {
		t.Fatal("example did not configure a full-message classifier", c)
	}
	for _, content := range []string{
		`{"stages":[{"name":"watch","type":"attention"},{"name":"cached","type":"sender_cache","source":"watch","label":"legal"}]}`,
		`{"stages":[{"name":"cached","type":"sender_cache","source":"other","label":"legal","attention":true}]}`,
	} {
		path := filepath.Join(t.TempDir(), "stages.json")
		if e = os.WriteFile(path, []byte(content), 0600); e != nil {
			t.Fatal(e)
		}
		if _, e = LoadStages(path); e == nil {
			t.Fatal("sender-level attention cache accepted")
		}
	}
}
