package cmd

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/config"
	"github.com/bitcanon/natt/internal/interpreter"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

func runBatch(t *testing.T, paths config.Paths, flash string, opts execOptions) (string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	err := withState(paths, flash, func(_ *nruntime.Runtime, _ interpreter.Store, session *interpreter.Session) error {
		return runCommands(session, opts, &out, &errOut)
	})
	return out.String(), err
}

func TestRunCommandsSavesImplicitlyAndReportsJSON(t *testing.T) {
	dir := t.TempDir()
	paths := config.Paths{Directory: filepath.Join(dir, "config")}
	flash := filepath.Join(dir, "flash")

	out, err := runBatch(t, paths, flash, execOptions{commands: []string{"conf t\nproject scripted", "end"}, json: true})
	if err != nil {
		t.Fatal(err)
	}
	var report execReport
	if err := json.Unmarshal([]byte(out), &report); err != nil || !report.OK || !report.Saved || len(report.Results) != 3 {
		t.Fatalf("report = %+v, %v\n%s", report, err, out)
	}

	out, err = runBatch(t, paths, flash, execOptions{commands: []string{"use project scripted", "show task status all"}, json: true})
	if err != nil || !strings.Contains(out, `"data": []`) {
		t.Fatalf("scoped show = %v\n%s", err, out)
	}
	if strings.Contains(out, `"saved": true`) {
		t.Fatalf("read-only run saved:\n%s", out)
	}
}

func TestRunCommandsFailureStopsAndDiscards(t *testing.T) {
	dir := t.TempDir()
	paths := config.Paths{Directory: filepath.Join(dir, "config")}
	flash := filepath.Join(dir, "flash")

	out, err := runBatch(t, paths, flash, execOptions{commands: []string{"conf t", "project doomed", "bogus", "project never"}, json: true})
	if err == nil || !Reported(err) {
		t.Fatalf("error = %v", err)
	}
	var report execReport
	if err := json.Unmarshal([]byte(out), &report); err != nil || report.OK || report.Saved || len(report.Results) != 3 {
		t.Fatalf("report = %+v, %v", report, err)
	}
	err = withState(paths, flash, func(state *nruntime.Runtime, _ interpreter.Store, _ *interpreter.Session) error {
		for _, p := range state.Running().Projects {
			if p.Name == "doomed" {
				t.Fatal("failed run was saved")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
