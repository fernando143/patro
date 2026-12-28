package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setHome points the user's home directory at dir. os.UserHomeDir reads HOME
// on Unix and USERPROFILE on Windows; leaving USERPROFILE alone lets these
// tests read the developer's real ~/.config/patro/config.yaml on Windows.
func setHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

// writeConfig writes content to <dir>/config.yaml and returns its path.
func writeConfig(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadDefaultsForMissingFile(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "config.yaml")

	cfg, err := Load(missing)
	if err != nil {
		t.Fatalf("Load(%q): %v", missing, err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, "Videos/obs"); cfg.Inbox != want {
		t.Errorf("Inbox = %q, want %q", cfg.Inbox, want)
	}
	if want := filepath.Join(dir, "knowledge"); cfg.Library != want {
		t.Errorf("Library = %q, want %q", cfg.Library, want)
	}
	wantExt := []string{".mkv", ".mp4", ".mov", ".webm"}
	if strings.Join(cfg.VideoExtensions, ",") != strings.Join(wantExt, ",") {
		t.Errorf("VideoExtensions = %v, want %v", cfg.VideoExtensions, wantExt)
	}
	if cfg.StabilityChecks != 2 {
		t.Errorf("StabilityChecks = %d, want 2", cfg.StabilityChecks)
	}
	if cfg.StabilityIntervalSeconds != 5 {
		t.Errorf("StabilityIntervalSeconds = %d, want 5", cfg.StabilityIntervalSeconds)
	}
	if cfg.AnalyzerBackend != "kimi" {
		t.Errorf("AnalyzerBackend = %q, want %q", cfg.AnalyzerBackend, "kimi")
	}
	if cfg.EmbeddingBackend != "cybertron" {
		t.Errorf("EmbeddingBackend = %q, want %q", cfg.EmbeddingBackend, "cybertron")
	}
	if cfg.MergeThreshold != 0.90 {
		t.Errorf("MergeThreshold = %v, want %v", cfg.MergeThreshold, 0.90)
	}
	if cfg.NewTopicThreshold != 0.70 {
		t.Errorf("NewTopicThreshold = %v, want %v", cfg.NewTopicThreshold, 0.70)
	}
	if cfg.TopicPromptLimit != 50 {
		t.Errorf("TopicPromptLimit = %d, want %d", cfg.TopicPromptLimit, 50)
	}
	if cfg.BinaryPath("kimi") != "kimi" {
		t.Errorf("KimiPath = %q, want %q", cfg.BinaryPath("kimi"), "kimi")
	}
	if cfg.BinaryPath("claude") != "claude" {
		t.Errorf("ClaudePath = %q, want %q", cfg.BinaryPath("claude"), "claude")
	}
	if cfg.BinaryPath("codex") != "codex" {
		t.Errorf("CodexPath = %q, want %q", cfg.BinaryPath("codex"), "codex")
	}
	if cfg.Dir != dir {
		t.Errorf("Dir = %q, want %q", cfg.Dir, dir)
	}
	if want := filepath.Join(dir, ".state"); cfg.StateDir() != want {
		t.Errorf("StateDir() = %q, want %q", cfg.StateDir(), want)
	}
	if want := filepath.Join(dir, "patro.log"); cfg.LogFile() != want {
		t.Errorf("LogFile() = %q, want %q", cfg.LogFile(), want)
	}
}

func TestLoadMergesYAMLOverrides(t *testing.T) {
	dir := t.TempDir()
	path := writeConfig(t, dir, `
inbox: ~/recordings
library: ./notes
stability_checks: 4
analyzer_backend: LeMUR
embedding_backend: CYBERTRON
merge_threshold: 0.95
new_topic_threshold: 0.6
topic_prompt_limit: 25
kimi_path: /opt/kimi
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%q): %v", path, err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, "recordings"); cfg.Inbox != want {
		t.Errorf("Inbox = %q, want %q", cfg.Inbox, want)
	}
	if want := filepath.Join(dir, "notes"); cfg.Library != want {
		t.Errorf("Library = %q, want %q", cfg.Library, want)
	}
	if cfg.StabilityChecks != 4 {
		t.Errorf("StabilityChecks = %d, want 4", cfg.StabilityChecks)
	}
	// Keys absent from the YAML keep their defaults.
	if cfg.StabilityIntervalSeconds != 5 {
		t.Errorf("StabilityIntervalSeconds = %d, want 5", cfg.StabilityIntervalSeconds)
	}
	// Backend is trimmed and lowercased.
	if cfg.AnalyzerBackend != "lemur" {
		t.Errorf("AnalyzerBackend = %q, want %q", cfg.AnalyzerBackend, "lemur")
	}
	if cfg.EmbeddingBackend != "cybertron" {
		t.Errorf("EmbeddingBackend = %q, want %q", cfg.EmbeddingBackend, "cybertron")
	}
	if cfg.MergeThreshold != 0.95 {
		t.Errorf("MergeThreshold = %v, want %v", cfg.MergeThreshold, 0.95)
	}
	if cfg.NewTopicThreshold != 0.6 {
		t.Errorf("NewTopicThreshold = %v, want %v", cfg.NewTopicThreshold, 0.6)
	}
	if cfg.TopicPromptLimit != 25 {
		t.Errorf("TopicPromptLimit = %d, want %d", cfg.TopicPromptLimit, 25)
	}
	if cfg.BinaryPath("kimi") != "/opt/kimi" {
		t.Errorf("KimiPath = %q, want %q", cfg.BinaryPath("kimi"), "/opt/kimi")
	}
	if cfg.BinaryPath("claude") != "claude" {
		t.Errorf("ClaudePath = %q, want %q", cfg.BinaryPath("claude"), "claude")
	}
}

func TestLoadInvalidBackend(t *testing.T) {
	dir := t.TempDir()
	path := writeConfig(t, dir, "analyzer_backend: bogus\n")

	_, err := Load(path)
	if err == nil {
		t.Fatal("Load() succeeded, want an invalid-backend error")
	}
	for _, want := range []string{"bogus", "kimi, claude, codex, pi, lemur"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

func TestLoadInvalidEmbeddingBackend(t *testing.T) {
	dir := t.TempDir()
	path := writeConfig(t, dir, "embedding_backend: bogus\n")

	_, err := Load(path)
	if err == nil {
		t.Fatal("Load() succeeded, want an invalid-embedding-backend error")
	}
	for _, want := range []string{"bogus", strings.Join(ValidEmbeddingBackends(), ", ")} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

func TestLoadNormalizesExtensions(t *testing.T) {
	dir := t.TempDir()
	path := writeConfig(t, dir, "video_extensions: [MKV, mp4, .MOV, ' .WebM ']\n")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%q): %v", path, err)
	}
	want := []string{".mkv", ".mp4", ".mov", ".webm"}
	if strings.Join(cfg.VideoExtensions, ",") != strings.Join(want, ",") {
		t.Errorf("VideoExtensions = %v, want %v", cfg.VideoExtensions, want)
	}

	for _, video := range []string{"a.mkv", "/tmp/B.MP4", "clip.Mov"} {
		if !cfg.IsVideo(video) {
			t.Errorf("IsVideo(%q) = false, want true", video)
		}
	}
	for _, other := range []string{"a.txt", "noext", "a.mkv.bak"} {
		if cfg.IsVideo(other) {
			t.Errorf("IsVideo(%q) = true, want false", other)
		}
	}
}

func TestLoadResolvesRelativePathsAgainstDir(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "sub", "dir")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	path := writeConfig(t, nested, "inbox: inbox\nlibrary: ../shared\n")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%q): %v", path, err)
	}
	if want := filepath.Join(nested, "inbox"); cfg.Inbox != want {
		t.Errorf("Inbox = %q, want %q", cfg.Inbox, want)
	}
	if want := filepath.Join(dir, "sub", "shared"); cfg.Library != want {
		t.Errorf("Library = %q, want %q", cfg.Library, want)
	}
	if cfg.Dir != nested {
		t.Errorf("Dir = %q, want %q", cfg.Dir, nested)
	}
}

func TestLoadMalformedYAML(t *testing.T) {
	dir := t.TempDir()
	path := writeConfig(t, dir, "inbox: [unclosed\n")

	if _, err := Load(path); err == nil {
		t.Fatal("Load() succeeded on malformed YAML, want an error")
	}
}

func TestLoadEmptyFlagPrefersCanonicalUserConfigOverLocalConfig(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	userConfigDir := filepath.Join(home, ".config", "patro")
	if err := os.MkdirAll(userConfigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	userPath := writeConfig(t, userConfigDir, "stability_checks: 3\n")

	dir := t.TempDir()
	writeConfig(t, dir, "stability_checks: 9\n")
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load(\"\"): %v", err)
	}
	if cfg.StabilityChecks != 3 {
		t.Errorf("StabilityChecks = %d, want 3 (from the canonical user config)", cfg.StabilityChecks)
	}
	if cfg.Path != userPath {
		t.Errorf("Path = %q, want the canonical user config", cfg.Path)
	}
}

func TestLoadEmptyFlagFallsBackToUserConfigPath(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	userConfigDir := filepath.Join(home, ".config", "patro")
	if err := os.MkdirAll(userConfigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, userConfigDir, "stability_checks: 3\n")

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	noLocalConfig := t.TempDir()
	if err := os.Chdir(noLocalConfig); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load(\"\"): %v", err)
	}
	if cfg.StabilityChecks != 3 {
		t.Errorf("StabilityChecks = %d, want 3 (from the user config path)", cfg.StabilityChecks)
	}
}

func TestLoadEmptyFlagNoConfigAnywhereUsesDefaults(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load(\"\"): %v", err)
	}
	wantPath := filepath.Join(home, ".config", "patro", "config.yaml")
	if cfg.Path != wantPath {
		t.Errorf("Path = %q, want the canonical user config %q", cfg.Path, wantPath)
	}
	if cfg.Dir != filepath.Dir(wantPath) {
		t.Errorf("Dir = %q, want %q", cfg.Dir, filepath.Dir(wantPath))
	}
}

func TestLoadEmptyFlagMigratesLocalConfigWhenCanonicalConfigIsMissing(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	dir := t.TempDir()
	localPath := writeConfig(t, dir, "stability_checks: 9\n")

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load(\"\"): %v", err)
	}
	canonicalPath := filepath.Join(home, ".config", "patro", "config.yaml")
	if cfg.Path != canonicalPath {
		t.Errorf("Path = %q, want %q", cfg.Path, canonicalPath)
	}
	if cfg.StabilityChecks != 9 {
		t.Errorf("StabilityChecks = %d, want migrated local value 9", cfg.StabilityChecks)
	}
	if _, err := os.Stat(canonicalPath); err != nil {
		t.Fatalf("canonical config was not created: %v", err)
	}
	if _, err := os.Stat(localPath); err != nil {
		t.Fatalf("local config was unexpectedly removed: %v", err)
	}
}

func TestValidAnalyzerBackendsReturnsIndependentCopy(t *testing.T) {
	got := ValidAnalyzerBackends()
	if len(got) == 0 {
		t.Fatal("ValidAnalyzerBackends() returned no backends")
	}
	got[0] = "corrupted"

	again := ValidAnalyzerBackends()
	if again[0] == "corrupted" {
		t.Error("mutating a returned slice corrupted the package's internal list")
	}
}

func TestValidEmbeddingBackendsReturnsIndependentCopy(t *testing.T) {
	got := ValidEmbeddingBackends()
	if len(got) == 0 {
		t.Fatal("ValidEmbeddingBackends() returned no backends")
	}
	got[0] = "corrupted"

	again := ValidEmbeddingBackends()
	if again[0] == "corrupted" {
		t.Error("mutating a returned slice corrupted the package's internal list")
	}
}

func TestUserConfigPath(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)

	want := filepath.Join(home, ".config", "patro", "config.yaml")
	if got := UserConfigPath(); got != want {
		t.Errorf("UserConfigPath() = %q, want %q", got, want)
	}
}

// Windows users spell the home directory ~\path, so the same expansion has to
// accept a backslash after the tilde instead of silently treating the value as
// a relative directory literally named "~".
func TestResolvePathExpandsWindowsStyleTilde(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)

	got := ResolvePath(`~\Videos\obs\config.yaml`)
	if !strings.HasPrefix(got, home) {
		t.Fatalf(`ResolvePath(~\Videos\obs\config.yaml) = %q, want it under %q`, got, home)
	}
	// Everything after the tilde is one path, so no separator is invented
	// in the middle of it: on Unix a backslash is an ordinary character, and
	// asserting a slash there would pin Windows' separator as the contract.
	want := filepath.Join(home, `Videos\obs\config.yaml`)
	if got != want {
		t.Errorf(`ResolvePath(~\Videos\obs\config.yaml) = %q, want %q`, got, want)
	}
}

func TestAPIKeyMissingAndSet(t *testing.T) {
	cfg := &Config{}

	t.Setenv(APIKeyEnvVar, "")
	if _, err := cfg.APIKey(); err == nil {
		t.Error("APIKey() = nil error, want an error when unset")
	}

	t.Setenv(APIKeyEnvVar, "  secret-key  ")
	got, err := cfg.APIKey()
	if err != nil {
		t.Fatalf("APIKey() error = %v, want nil", err)
	}
	if got != "secret-key" {
		t.Errorf("APIKey() = %q, want trimmed %q", got, "secret-key")
	}
}

func TestBinaryPathsFallBackToTheRegistryDefaults(t *testing.T) {
	tests := []struct {
		name  string
		extra map[string]any
		want  string
	}{
		{"absent key falls back", map[string]any{}, "kimi"},
		{"blank value falls back", map[string]any{"kimi_path": "   "}, "kimi"},
		{"non-string value falls back", map[string]any{"kimi_path": 42}, "kimi"},
		{"set value wins", map[string]any{"kimi_path": "/opt/bin/kimi"}, "/opt/bin/kimi"},
		{"surrounding space is trimmed", map[string]any{"kimi_path": " /opt/bin/kimi "}, "/opt/bin/kimi"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := binaryPaths(tt.extra)["kimi"]; got != tt.want {
				t.Errorf("binaryPaths(%v)[\"kimi\"] = %q, want %q", tt.extra, got, tt.want)
			}
		})
	}
}

// TestBinaryPathsSkipsHostedBackends guards against writing a meaningless
// path entry for a backend that runs in the cloud.
func TestBinaryPathsSkipsHostedBackends(t *testing.T) {
	if _, ok := binaryPaths(map[string]any{})["lemur"]; ok {
		t.Error("binaryPaths included an entry for the hosted lemur backend")
	}
}

// TestLoadKeepsFlatBinaryPathKeys is the compatibility test that matters
// most here: kimi_path, claude_path and codex_path are top-level keys in
// every installed user's config.yaml. Reading them through the registry
// must not change what a hand-written file means.
func TestLoadKeepsFlatBinaryPathKeys(t *testing.T) {
	dir := t.TempDir()
	path := writeConfig(t, dir, "analyzer_backend: claude\nclaude_path: /opt/custom/claude\n")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got := cfg.BinaryPath("claude"); got != "/opt/custom/claude" {
		t.Errorf("BinaryPath(claude) = %q, want the configured %q", got, "/opt/custom/claude")
	}
	if got := cfg.BinaryPath("kimi"); got != "kimi" {
		t.Errorf("BinaryPath(kimi) = %q, want the default %q", got, "kimi")
	}
}

func TestLoadAbsolutePathsAreKept(t *testing.T) {
	dir := t.TempDir()
	inbox := filepath.Join(dir, "abs-inbox")
	path := writeConfig(t, dir, "inbox: "+inbox+"\n")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%q): %v", path, err)
	}
	if cfg.Inbox != inbox {
		t.Errorf("Inbox = %q, want %q", cfg.Inbox, inbox)
	}
}

func TestLoadVoiceprintDefaults(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(filepath.Join(dir, "config.yaml"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.FFmpegPath != "ffmpeg" {
		t.Errorf("FFmpegPath = %q, want %q", cfg.FFmpegPath, "ffmpeg")
	}
	if cfg.VoiceprintEncoderPath != "" {
		t.Errorf("VoiceprintEncoderPath = %q, want empty by default", cfg.VoiceprintEncoderPath)
	}
	if want := filepath.Join(dir, "voiceprints.json"); cfg.VoiceprintGalleryPath != want {
		t.Errorf("VoiceprintGalleryPath = %q, want %q", cfg.VoiceprintGalleryPath, want)
	}
	if cfg.VoiceMatchThreshold != 0.55 {
		t.Errorf("VoiceMatchThreshold = %v, want 0.55", cfg.VoiceMatchThreshold)
	}
	if cfg.VoiceMatchMargin != 0.10 {
		t.Errorf("VoiceMatchMargin = %v, want 0.10", cfg.VoiceMatchMargin)
	}
}

func TestLoadVoiceprintOverrides(t *testing.T) {
	dir := t.TempDir()
	path := writeConfig(t, dir, `ffmpeg_path: /opt/bin/ffmpeg
voiceprint_encoder_path: /opt/bin/voice-encoder
voiceprint_gallery: voices/gallery.json
voice_match_threshold: 0.71
voice_match_margin: 0.05
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.FFmpegPath != "/opt/bin/ffmpeg" {
		t.Errorf("FFmpegPath = %q, want /opt/bin/ffmpeg", cfg.FFmpegPath)
	}
	if cfg.VoiceprintEncoderPath != "/opt/bin/voice-encoder" {
		t.Errorf("VoiceprintEncoderPath = %q, want /opt/bin/voice-encoder", cfg.VoiceprintEncoderPath)
	}
	if want := filepath.Join(dir, "voices/gallery.json"); cfg.VoiceprintGalleryPath != want {
		t.Errorf("VoiceprintGalleryPath = %q, want %q", cfg.VoiceprintGalleryPath, want)
	}
	if cfg.VoiceMatchThreshold != 0.71 {
		t.Errorf("VoiceMatchThreshold = %v, want 0.71", cfg.VoiceMatchThreshold)
	}
	if cfg.VoiceMatchMargin != 0.05 {
		t.Errorf("VoiceMatchMargin = %v, want 0.05", cfg.VoiceMatchMargin)
	}
}

func TestResolveBundledVoiceprintFiles(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	encoder := filepath.Join(binDir, "patro-voiceprint-encoder"+exeSuffix())
	if err := os.WriteFile(encoder, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	model := filepath.Join(root, "share", "patro", "wespeaker.onnx")
	if err := os.MkdirAll(filepath.Dir(model), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model, []byte("onnx"), 0o644); err != nil {
		t.Fatal(err)
	}

	gotEncoder, gotModel := bundledVoiceprintFiles(binDir)
	if gotEncoder != encoder {
		t.Errorf("encoder = %q, want %q", gotEncoder, encoder)
	}
	if gotModel != model {
		t.Errorf("model = %q, want %q", gotModel, model)
	}
}

func TestResolveBundledVoiceprintFilesAbsent(t *testing.T) {
	gotEncoder, gotModel := bundledVoiceprintFiles(t.TempDir())
	if gotEncoder != "" || gotModel != "" {
		t.Errorf("bundled files = %q / %q, want both empty when nothing is installed", gotEncoder, gotModel)
	}
}

func TestResolveVoiceprintPathsUsesBundledEncoderWithExplicitModel(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	encoder := filepath.Join(binDir, "patro-voiceprint-encoder"+exeSuffix())
	if err := os.WriteFile(encoder, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "wespeaker.onnx"), []byte("onnx"), 0o644); err != nil {
		t.Fatal(err)
	}

	gotEncoder, gotModel := resolveVoiceprintPaths("", "/models/custom.onnx", binDir)
	if gotEncoder != encoder {
		t.Errorf("encoder = %q, want the bundled encoder %q", gotEncoder, encoder)
	}
	if gotModel != "/models/custom.onnx" {
		t.Errorf("model = %q, want the explicit model to win", gotModel)
	}
}

func TestResolveVoiceprintPathsSkipsWhenModelIsMissing(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "patro-voiceprint-encoder"+exeSuffix()), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}

	gotEncoder, gotModel := resolveVoiceprintPaths("", "", binDir)
	if gotEncoder != "" || gotModel != "" {
		t.Errorf("paths = %q / %q, want both empty when the bundled model is missing", gotEncoder, gotModel)
	}
}

func TestResolveVoiceprintPathsKeepsExplicitConfig(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "patro-voiceprint-encoder"+exeSuffix()), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "wespeaker.onnx"), []byte("onnx"), 0o644); err != nil {
		t.Fatal(err)
	}

	gotEncoder, gotModel := resolveVoiceprintPaths("/opt/my-encoder", "", binDir)
	if gotEncoder != "/opt/my-encoder" {
		t.Errorf("encoder = %q, want the explicit encoder", gotEncoder)
	}
	if gotModel != filepath.Join(binDir, "wespeaker.onnx") {
		t.Errorf("model = %q, want the bundled model", gotModel)
	}
}
