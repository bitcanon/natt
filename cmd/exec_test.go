package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bitcanon/natt/internal/config"
	"github.com/bitcanon/natt/internal/interpreter"
	"github.com/bitcanon/natt/internal/model"
	nruntime "github.com/bitcanon/natt/internal/runtime"
)

func TestRemoteExecEncoding(t *testing.T) {
	opts := execOptions{commands: []string{"show task status | include home", `show project "Test, 你好"`}, json: true, yes: true}
	encoded, err := encodeRemoteExec(opts)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(encoded, " \t\r\n'\"$;|&(){}\\") {
		t.Fatalf("unsafe SSH command encoding: %q", encoded)
	}
	decoded, err := decodeRemoteExec(encoded)
	if err != nil || !decoded.json || !decoded.yes || len(decoded.commands) != 2 || decoded.commands[1] != opts.commands[1] {
		t.Fatalf("remote options = %+v, %v", decoded, err)
	}
	if _, err := decodeRemoteExec(remoteExecPrefix + "!"); err == nil {
		t.Fatal("invalid remote encoding was accepted")
	}
}

func TestRemoteCommandsStopWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	state := nruntime.New(model.Default())
	session := interpreter.New(state, "test")
	var out bytes.Buffer
	err := runCommandsWithSave(ctx, session, execOptions{commands: []string{"conf t", "project unwanted"}, json: true}, &out, false)
	var report execReport
	if err == nil || !Reported(err) || json.Unmarshal(out.Bytes(), &report) != nil || report.OK || len(report.Results) != 0 || len(state.Running().Projects) != 0 {
		t.Fatalf("cancelled run = %q, %v", out.String(), err)
	}
}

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
