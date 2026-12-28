package analyzer

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fernando143/patro/internal/domain/meeting"
	"github.com/fernando143/patro/internal/platform/config"
)

// ---- Fake analyzer CLI infrastructure --------------------------------------
//
// The fake CLIs below must behave like the real kimi/claude/codex processes:
// receive argv, write stdout/stderr, exit with a code, and block long enough
// for the timeout tests. On Unix that is a shell script. On Windows a `#!`
// script cannot be started, so fakeCLI materializes the *test binary itself*
// and re-executes it in a control-file-driven helper mode (TestMain and
// runFakeAnalyzer). Direct execution keeps argv byte-exact for the tests
// that assert on arguments; the npm `.cmd` shim path is exercised separately
// and directly by TestExecCLIRunsACmdShim.

// fakeControlEnv carries the path of the control file from a test to its
// helper-process fake CLI.
const fakeControlEnv = "PATRO_FAKE_CLI_CONTROL"

// fakeControl describes what a fake CLI does when run. It is interpreted by
// the generated shell script on Unix and by runFakeAnalyzer on Windows.
type fakeControl struct {
	Stdout       string // exact bytes written to stdout (a newline is appended)
	StdoutFile   string // file whose contents are copied verbatim to stdout
	Stderr       string // exact bytes written to stderr (no newline appended)
	Exit         int    // process exit code
	EchoArgs     string // if set, cwd + argv (one per line) are written to this file
	RequireArg   string // if set, exit 1 with a stderr message when argv lacks it
	SleepSeconds int    // if > 0, block this long so a context timeout kills the fake
}

func TestMain(m *testing.M) {
	if controlFile := os.Getenv(fakeControlEnv); controlFile != "" {
		os.Exit(runFakeAnalyzer(controlFile))
	}
	os.Exit(m.Run())
}

// fakeCLI materializes an executable fake analyzer CLI in dir and returns
// its path: a shell script on Unix, the re-executed test binary on Windows.
func fakeCLI(t *testing.T, dir, name string, ctrl fakeControl) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		return fakeCLIHelper(t, ctrl)
	}
	return fakeCLIScript(t, dir, name, ctrl)
}

// fakeCLIHelper arms the helper-process mode: it writes the control file and
// returns the test binary's own path as the "CLI" to run.
func fakeCLIHelper(t *testing.T, ctrl fakeControl) string {
	t.Helper()
	controlFile := filepath.Join(t.TempDir(), "fake-cli-control.json")
	data, err := json.Marshal(ctrl)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(controlFile, data, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakeControlEnv, controlFile)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

// fakeCLIScript renders ctrl as a POSIX shell script.
func fakeCLIScript(t *testing.T, dir, name string, ctrl fakeControl) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	if ctrl.EchoArgs != "" {
		b.WriteString("{ pwd; printf '%s\\n' \"$@\"; } > \"" + ctrl.EchoArgs + "\"\n")
	}
	if ctrl.RequireArg != "" {
		b.WriteString("case \" $* \" in *' " + ctrl.RequireArg + " '*) ;; *) echo 'Error: missing required argument " +
			ctrl.RequireArg + "' >&2; exit 1;; esac\n")
	}
	if ctrl.StdoutFile != "" {
		b.WriteString("cat \"" + ctrl.StdoutFile + "\"\n")
	}
	if ctrl.Stdout != "" {
		b.WriteString("printf '%s\\n' '" + ctrl.Stdout + "'\n")
	}
	if ctrl.Stderr != "" {
		b.WriteString("printf '%s' '" + ctrl.Stderr + "' >&2\n")
	}
	if ctrl.SleepSeconds > 0 {
		// exec replaces the shell with sleep itself, so the kill on context
		// timeout reaches the process actually holding stdout/stderr open.
		b.WriteString(fmt.Sprintf("exec sleep %d\n", ctrl.SleepSeconds))
	}
	if ctrl.Exit != 0 {
		b.WriteString(fmt.Sprintf("exit %d\n", ctrl.Exit))
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(b.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// runFakeAnalyzer is the helper-process half of fakeCLI: the test binary
// re-executes itself with fakeControlEnv set and behaves like the fake CLI
// described by the control file, then exits without running any tests.
func runFakeAnalyzer(controlFile string) int {
	data, err := os.ReadFile(controlFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake CLI: cannot read control file:", err)
		return 2
	}
	var ctrl fakeControl
	if err := json.Unmarshal(data, &ctrl); err != nil {
		fmt.Fprintln(os.Stderr, "fake CLI: cannot parse control file:", err)
		return 2
	}
	args := os.Args[1:]
	if ctrl.EchoArgs != "" {
		var b strings.Builder
		if wd, wdErr := os.Getwd(); wdErr == nil {
			b.WriteString(wd + "\n")
		}
		for _, a := range args {
			b.WriteString(a + "\n")
		}
		_ = os.WriteFile(ctrl.EchoArgs, []byte(b.String()), 0o644)
	}
	if ctrl.RequireArg != "" && !slices.Contains(args, ctrl.RequireArg) {
		fmt.Fprintf(os.Stderr, "Error: missing required argument %s\n", ctrl.RequireArg)
		return 1
	}
	if ctrl.StdoutFile != "" {
		if stream, streamErr := os.ReadFile(ctrl.StdoutFile); streamErr == nil {
			_, _ = os.Stdout.Write(stream)
		}
	}
	if ctrl.Stdout != "" {
		_, _ = os.Stdout.WriteString(ctrl.Stdout + "\n")
	}
	if ctrl.Stderr != "" {
		_, _ = os.Stderr.WriteString(ctrl.Stderr)
	}
	if ctrl.SleepSeconds > 0 {
		time.Sleep(time.Duration(ctrl.SleepSeconds) * time.Second)
	}
	return ctrl.Exit
}

// optionsFrom keeps these tests expressing intent as a *config.Config while
// AnalyzeCLI takes only the four values it actually uses.
func optionsFrom(cfg *config.Config) CLIOptions {
	return CLIOptions{
		Backend:    cfg.AnalyzerBackend,
		BinaryPath: cfg.BinaryPath(cfg.AnalyzerBackend),
		WorkDir:    cfg.Dir,
		StateDir:   cfg.StateDir(),
	}
}

func TestAssistantTextStringContent(t *testing.T) {
	stream := `{"role":"assistant","content":"first"}
{"role":"assistant","content":"second"}`
	if got := assistantText(stream); got != "first\nsecond" {
		t.Errorf("assistantText = %q, want %q", got, "first\nsecond")
	}
}

func TestAssistantTextBlockContent(t *testing.T) {
	stream := `{"role":"assistant","content":[{"type":"text","text":"alpha"},{"type":"tool_use","text":"skip me"},{"type":"text","text":""},{"type":"text"},{"type":"text","text":"beta"}]}`
	if got := assistantText(stream); got != "alpha\nbeta" {
		t.Errorf("assistantText = %q, want %q", got, "alpha\nbeta")
	}
}

func TestAssistantTextSkipsNoise(t *testing.T) {
	stream := `
{"role":"system","content":"meta"}
{"role":"user","content":"question"}

not valid JSON at all
["a", "json", "array"]
"a json string"
{"role":"assistant","content":"kept"}
{"role":"tool_result","content":"result"}
{"content":"no role"}
{"role":"assistant"}
`
	if got := assistantText(stream); got != "kept" {
		t.Errorf("assistantText = %q, want %q", got, "kept")
	}
}

func TestAssistantTextClaudeCodeEnvelope(t *testing.T) {
	stream := `{"type":"system","subtype":"init","session_id":"s1"}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"nested one"}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"ignored"}]}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"Read"},{"type":"text","text":"nested two"}]}}
{"type":"result","subtype":"success","result":"final"}`
	if got := assistantText(stream); got != "nested one\nnested two" {
		t.Errorf("assistantText = %q, want %q", got, "nested one\nnested two")
	}
}

func TestAssistantTextCodexJSONLEnvelope(t *testing.T) {
	stream := `{"type":"thread.started","thread_id":"s1"}
{"type":"item.completed","item":{"type":"agent_message","text":"first"}}
{"type":"item.completed","item":{"type":"command_execution","command":"cat transcript.txt"}}
{"type":"item.completed","item":{"type":"agent_message","text":"second"}}
{"type":"turn.completed"}`
	if got := assistantText(stream); got != "first\nsecond" {
		t.Errorf("assistantText = %q, want %q", got, "first\nsecond")
	}
}

func TestAssistantTextEmpty(t *testing.T) {
	if got := assistantText("\n \n\t\n"); got != "" {
		t.Errorf("assistantText = %q, want empty", got)
	}
}

func TestWriteTranscriptFileWithUtterances(t *testing.T) {
	stateDir := filepath.Join(t.TempDir(), ".state")
	tr := &meeting.TranscriptResult{
		ID: "abc123",
		Utterances: []meeting.Utterance{
			{Speaker: "A", Text: "hello"},
			{Speaker: "B", Text: "hi there"},
		},
	}
	path, err := writeTranscriptFile(tr, stateDir)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(stateDir, "tmp", "transcript-abc123.txt"); path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Speaker A: hello\n\nSpeaker B: hi there\n"; string(data) != want {
		t.Errorf("content = %q, want %q", data, want)
	}
}

func TestWriteTranscriptFilePlainText(t *testing.T) {
	stateDir := filepath.Join(t.TempDir(), ".state")
	tr := &meeting.TranscriptResult{ID: "x y", Text: "raw transcript text"}
	path, err := writeTranscriptFile(tr, stateDir)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "raw transcript text\n"; string(data) != want {
		t.Errorf("content = %q, want %q", data, want)
	}
}

func TestRunCLITimeout(t *testing.T) {
	dir := t.TempDir()
	binaryPath := fakeCLI(t, dir, "slow-cli", fakeControl{SleepSeconds: 1})
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	_, err := runCLI(ctx, binaryPath, nil, dir, "kimi", "")
	if err == nil {
		t.Fatal("runCLI returned nil error after the context deadline")
	}
	want := fmt.Sprintf("kimi did not finish within %ds; aborting analysis", cliTimeoutSeconds)
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
}

func TestAnalyzeCLISuccess(t *testing.T) {
	dir := t.TempDir()

	inner := `{"meeting": {"title": "FromCLI", "summary": "via cli"}, "topics": [{"slug": "cli-topic"}]}`
	assistantLine, err := json.Marshal(map[string]any{"role": "assistant", "content": inner})
	if err != nil {
		t.Fatal(err)
	}
	introLine, err := json.Marshal(map[string]any{"role": "assistant", "content": "Here is the analysis:"})
	if err != nil {
		t.Fatal(err)
	}
	streamFile := filepath.Join(dir, "stream.jsonl")
	stream := "{\"role\":\"system\",\"type\":\"meta\"}\n" +
		string(introLine) + "\n" +
		"not json\n" +
		string(assistantLine) + "\n" +
		"{\"role\":\"user\",\"content\":\"ignored\"}\n"
	if err := os.WriteFile(streamFile, []byte(stream), 0o644); err != nil {
		t.Fatal(err)
	}

	// The fake CLI records its cwd and argv, then emits the canned stream.
	invocationFile := filepath.Join(dir, "invocation.txt")
	kimiPath := fakeCLI(t, dir, "fake-kimi", fakeControl{StdoutFile: streamFile, EchoArgs: invocationFile})

	cfg := &config.Config{BinaryPaths: map[string]string{"kimi": kimiPath}, Dir: dir, AnalyzerBackend: "kimi"}
	tr := &meeting.TranscriptResult{
		ID:       "mtg1",
		Language: "en",
		Utterances: []meeting.Utterance{
			{Speaker: "A", Text: "let us migrate"},
		},
	}

	result, err := AnalyzeCLI(context.Background(), tr, []meeting.TopicRef{{Slug: "old", Name: "Old"}}, optionsFrom(cfg))
	if err != nil {
		t.Fatalf("AnalyzeCLI: %v", err)
	}
	if result.Title != "FromCLI" {
		t.Errorf("Title = %q, want %q", result.Title, "FromCLI")
	}
	if result.Summary != "via cli" {
		t.Errorf("Summary = %q, want %q", result.Summary, "via cli")
	}
	if len(result.Topics) != 1 || result.Topics[0].Slug != "cli-topic" || result.Topics[0].Name != "cli-topic" {
		t.Errorf("Topics = %v", result.Topics)
	}

	// The CLI ran in cfg.Dir with `-p <prompt> --output-format stream-json`.
	invocation, err := os.ReadFile(invocationFile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(invocation)
	if !strings.HasPrefix(text, dir+"\n-p\n") {
		t.Errorf("invocation should start with cwd and -p, got %q", text[:min(80, len(text))])
	}
	if !strings.HasSuffix(text, "--output-format\nstream-json\n") {
		t.Errorf("invocation should end with --output-format stream-json, got %q", text[max(0, len(text)-60):])
	}
	transcriptFile := filepath.Join(dir, ".state", "tmp", "transcript-mtg1.txt")
	if !strings.Contains(text, transcriptFile) {
		t.Errorf("prompt should reference the transcript file %q", transcriptFile)
	}
	if !strings.Contains(text, "You are analyzing a meeting transcript") {
		t.Error("prompt should contain the analyzer instructions")
	}
	if !strings.Contains(text, "- old: Old") {
		t.Error("prompt should list existing topics")
	}

	// The temporary transcript file is always removed afterwards.
	if _, err := os.Stat(transcriptFile); !os.IsNotExist(err) {
		t.Errorf("transcript file %q should have been removed", transcriptFile)
	}
}

func TestAnalyzeCLIClaudePassesVerbose(t *testing.T) {
	dir := t.TempDir()

	// Claude Code emits the nested envelope and requires --verbose with
	// `-p --output-format stream-json`; the fake fails without it.
	invocationFile := filepath.Join(dir, "invocation.txt")
	claudePath := fakeCLI(t, dir, "fake-claude", fakeControl{
		EchoArgs:   invocationFile,
		RequireArg: "--verbose",
		Stdout:     `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"{\"meeting\": {\"title\": \"FromClaude\", \"summary\": \"ok\"}, \"topics\": [{\"slug\": \"claude-topic\"}]}"}]}}`,
	})

	cfg := &config.Config{BinaryPaths: map[string]string{"claude": claudePath}, Dir: dir, AnalyzerBackend: "claude"}
	tr := &meeting.TranscriptResult{ID: "mtg-claude", Language: "en", Text: "transcript"}

	result, err := AnalyzeCLI(context.Background(), tr, nil, optionsFrom(cfg))
	if err != nil {
		t.Fatalf("AnalyzeCLI: %v", err)
	}
	if result.Title != "FromClaude" {
		t.Errorf("Title = %q, want %q", result.Title, "FromClaude")
	}
	if len(result.Topics) != 1 || result.Topics[0].Slug != "claude-topic" {
		t.Errorf("Topics = %v", result.Topics)
	}

	invocation, err := os.ReadFile(invocationFile)
	if err != nil {
		t.Fatal(err)
	}
	if text := string(invocation); !strings.HasSuffix(text, "--output-format\nstream-json\n--verbose\n") {
		t.Errorf("invocation should end with --output-format stream-json --verbose, got %q", text[max(0, len(text)-80):])
	}
}

func TestAnalyzeCLICodexUsesExecJSON(t *testing.T) {
	dir := t.TempDir()
	invocationFile := filepath.Join(dir, "invocation.txt")
	codexPath := fakeCLI(t, dir, "fake-codex", fakeControl{
		EchoArgs: invocationFile,
		Stdout:   `{"type":"item.completed","item":{"type":"agent_message","text":"{\"meeting\": {\"title\": \"FromCodex\", \"summary\": \"ok\"}, \"topics\": [{\"slug\": \"codex-topic\"}]}"}}`,
	})

	cfg := &config.Config{BinaryPaths: map[string]string{"codex": codexPath}, Dir: dir, AnalyzerBackend: "codex"}
	tr := &meeting.TranscriptResult{ID: "mtg-codex", Language: "en", Text: "transcript"}

	result, err := AnalyzeCLI(context.Background(), tr, nil, optionsFrom(cfg))
	if err != nil {
		t.Fatalf("AnalyzeCLI: %v", err)
	}
	if result.Title != "FromCodex" {
		t.Errorf("Title = %q, want %q", result.Title, "FromCodex")
	}
	if len(result.Topics) != 1 || result.Topics[0].Slug != "codex-topic" {
		t.Errorf("Topics = %v", result.Topics)
	}

	invocation, err := os.ReadFile(invocationFile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(invocation)
	for _, want := range []string{"exec", "--json", "--ephemeral", "--skip-git-repo-check", "--sandbox", "read-only"} {
		if !strings.Contains(text, "\n"+want+"\n") {
			t.Errorf("Codex invocation missing argument %q: %q", want, text)
		}
	}
}

func TestAnalyzeCLIBinaryNotFound(t *testing.T) {
	dir := t.TempDir()
	tr := &meeting.TranscriptResult{ID: "m1", Text: "text"}

	cfg := &config.Config{Dir: dir, AnalyzerBackend: "kimi", BinaryPaths: map[string]string{"kimi": filepath.Join(dir, "no-such-kimi")}}
	_, err := AnalyzeCLI(context.Background(), tr, nil, optionsFrom(cfg))
	if err == nil {
		t.Fatal("expected error for missing kimi binary")
	}
	want := fmt.Sprintf("'%s' executable not found. Install Kimi Code CLI "+
		"(https://www.kimi.com/code), adjust kimi_path in config.yaml, "+
		"or set analyzer_backend: lemur in config.yaml.", cfg.BinaryPath("kimi"))
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}

	cfg = &config.Config{Dir: dir, AnalyzerBackend: "claude", BinaryPaths: map[string]string{"claude": filepath.Join(dir, "no-such-claude")}}
	_, err = AnalyzeCLI(context.Background(), tr, nil, optionsFrom(cfg))
	if err == nil {
		t.Fatal("expected error for missing claude binary")
	}
	want = fmt.Sprintf("'%s' executable not found. Install Claude Code CLI, "+
		"adjust claude_path in config.yaml, or switch analyzer_backend to kimi/lemur.", cfg.BinaryPath("claude"))
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}

	cfg = &config.Config{Dir: dir, AnalyzerBackend: "codex", BinaryPaths: map[string]string{"codex": filepath.Join(dir, "no-such-codex")}}
	_, err = AnalyzeCLI(context.Background(), tr, nil, optionsFrom(cfg))
	if err == nil {
		t.Fatal("expected error for missing codex binary")
	}
	want = fmt.Sprintf("'%s' executable not found. Install Codex CLI, "+
		"adjust codex_path in config.yaml, or switch analyzer_backend to kimi/claude/lemur.", cfg.BinaryPath("codex"))
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
}

func TestAnalyzeCLINonZeroExit(t *testing.T) {
	dir := t.TempDir()
	kimiPath := fakeCLI(t, dir, "fake-kimi",
		fakeControl{Stderr: "fatal: something broke", Exit: 3})

	cfg := &config.Config{BinaryPaths: map[string]string{"kimi": kimiPath}, Dir: dir, AnalyzerBackend: "kimi"}
	tr := &meeting.TranscriptResult{ID: "m2", Text: "text"}
	_, err := AnalyzeCLI(context.Background(), tr, nil, optionsFrom(cfg))
	if err == nil {
		t.Fatal("expected error for non-zero exit")
	}
	if want := "kimi exited with code 3: fatal: something broke"; err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
}

func TestAnalyzeCLIStderrTruncatedTo1000(t *testing.T) {
	dir := t.TempDir()
	claudePath := fakeCLI(t, dir, "fake-claude", fakeControl{
		Stderr: strings.Repeat("e", 1500),
		Exit:   1,
	})

	cfg := &config.Config{BinaryPaths: map[string]string{"claude": claudePath}, Dir: dir, AnalyzerBackend: "claude"}
	tr := &meeting.TranscriptResult{ID: "m3", Text: "text"}
	_, err := AnalyzeCLI(context.Background(), tr, nil, optionsFrom(cfg))
	if err == nil {
		t.Fatal("expected error for non-zero exit")
	}
	if want := "claude exited with code 1: " + strings.Repeat("e", 1000); err.Error() != want {
		t.Errorf("error length = %d, want truncated stderr of 1000 chars", len(err.Error()))
	}
}

func TestAnalyzeCLINoAssistantText(t *testing.T) {
	dir := t.TempDir()
	claudePath := fakeCLI(t, dir, "fake-claude", fakeControl{
		Stdout: `{"role":"user","content":"no assistant here"}`,
	})

	cfg := &config.Config{BinaryPaths: map[string]string{"claude": claudePath}, Dir: dir, AnalyzerBackend: "claude"}
	tr := &meeting.TranscriptResult{ID: "m4", Text: "text"}
	_, err := AnalyzeCLI(context.Background(), tr, nil, optionsFrom(cfg))
	if err == nil {
		t.Fatal("expected error for empty assistant text")
	}
	if want := "claude produced no assistant text in its stream-json output"; err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}

	// The temporary transcript file is removed even on failure.
	transcriptFile := filepath.Join(dir, ".state", "tmp", "transcript-m4.txt")
	if _, statErr := os.Stat(transcriptFile); !os.IsNotExist(statErr) {
		t.Errorf("transcript file %q should have been removed", transcriptFile)
	}
}

func TestAnalyzeCLIUnknownBackend(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{Dir: dir, AnalyzerBackend: "lemur"}
	tr := &meeting.TranscriptResult{ID: "m5", Text: "text"}
	if _, err := AnalyzeCLI(context.Background(), tr, nil, optionsFrom(cfg)); err == nil {
		t.Fatal("expected error for non-CLI backend")
	}
}

func TestWriteTranscriptFileWithRecognisedIdentity(t *testing.T) {
	stateDir := filepath.Join(t.TempDir(), ".state")
	tr := &meeting.TranscriptResult{
		ID: "abc123",
		Utterances: []meeting.Utterance{
			{Speaker: "A", Identity: "Fernando", Text: "hello", Start: 0, End: 1500},
			{Speaker: "B", Text: "hi there"},
		},
	}
	path, err := writeTranscriptFile(tr, stateDir)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Fernando: hello\n\nSpeaker B: hi there\n"; string(data) != want {
		t.Errorf("content = %q, want %q", data, want)
	}
}
