package config

import "testing"

func clearTerminalEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range []string{"SHELLUX_MODE", "SHELLUX_INTEGRATED_TERMINAL", "TERM_PROGRAM", "TERMINAL_EMULATOR"} {
		t.Setenv(name, "")
	}
}

func TestResolvedTerminalMode(t *testing.T) {
	clearTerminalEnvironment(t)
	c := Default()
	for _, test := range []struct {
		columns, rows int
		want          string
	}{{140, 40, "full"}, {109, 40, "compact"}, {140, 17, "compact"}, {140, 12, "compact"}, {140, 11, "off"}, {80, 6, "off"}} {
		if got := c.ResolvedTerminalMode(test.columns, test.rows); got != test.want {
			t.Fatalf("ResolvedTerminalMode(%d, %d) = %q, want %q", test.columns, test.rows, got, test.want)
		}
	}
}

func TestIntegratedTerminalAndOverrides(t *testing.T) {
	clearTerminalEnvironment(t)
	c := Default()
	t.Setenv("TERM_PROGRAM", "vscode")
	if got := c.ResolvedTerminalMode(140, 40); got != TerminalModeOff {
		t.Fatalf("VS Code auto mode = %q", got)
	}
	t.Setenv("SHELLUX_MODE", "full")
	if got := c.ResolvedTerminalMode(80, 6); got != TerminalModeFull {
		t.Fatalf("full override = %q", got)
	}
	t.Setenv("SHELLUX_MODE", "compact")
	if got := c.ResolvedTerminalMode(140, 40); got != TerminalModeCompact {
		t.Fatalf("compact override = %q", got)
	}
	t.Setenv("SHELLUX_MODE", "typo")
	if got := c.ResolvedTerminalMode(140, 40); got != TerminalModeOff {
		t.Fatalf("invalid override = %q", got)
	}
}

func TestEffectiveTerminalCompactIsAdaptiveAndTemporary(t *testing.T) {
	clearTerminalEnvironment(t)
	c := Default()
	c.Background = "#123456"
	c.Style = "aurora"
	before := c.Clone()
	effective, mode := c.EffectiveTerminalConfig(t.TempDir(), 80, 15)
	if mode != TerminalModeCompact || effective.RuntimeProfile != "minimal" || effective.Background != "default" {
		t.Fatalf("compact config = mode %q, config %+v", mode, effective)
	}
	if c.Background != before.Background || c.TerminalMode != before.TerminalMode || c.SelectedProfile != before.SelectedProfile {
		t.Fatal("compact mode changed saved settings")
	}
}

func TestManualProfileSurvivesAutomaticCompaction(t *testing.T) {
	clearTerminalEnvironment(t)
	c := Default()
	if err := c.SelectProfile("focus"); err != nil {
		t.Fatal(err)
	}
	if got := c.ResolvedTerminalMode(80, 24); got != TerminalModeFull {
		t.Fatalf("manual focus mode = %q", got)
	}
	if got := c.ResolvedTerminalMode(80, 6); got != TerminalModeOff {
		t.Fatalf("unsafe manual focus mode = %q", got)
	}
}

func TestTerminalModeValidationAndLegacyDefault(t *testing.T) {
	clearTerminalEnvironment(t)
	loaded, err := decodeConfig([]byte(`{"automatic_updates":false}`))
	if err != nil || loaded.TerminalMode != TerminalModeAuto {
		t.Fatalf("legacy mode = %q, %v", loaded.TerminalMode, err)
	}
	loaded.TerminalMode = "invalid"
	if loaded.Validate() == nil {
		t.Fatal("invalid terminal mode was accepted")
	}
}
