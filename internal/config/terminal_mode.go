package config

import (
	"os"
	"strings"
)

const (
	TerminalModeAuto    = "auto"
	TerminalModeFull    = "full"
	TerminalModeCompact = "compact"
	TerminalModeOff     = "off"

	compactColumns = 110
	compactRows    = 18
	minimumRows    = 12
)

var TerminalModes = []string{TerminalModeAuto, TerminalModeFull, TerminalModeCompact, TerminalModeOff}

func ValidTerminalMode(mode string) bool {
	for _, candidate := range TerminalModes {
		if mode == candidate {
			return true
		}
	}
	return false
}

// IntegratedTerminal reports high-confidence editor terminals. Geometry is
// evaluated separately, so unknown editors still degrade safely when small.
func IntegratedTerminal() bool {
	return integratedTerminal(os.Getenv)
}

func integratedTerminal(getenv func(string) string) bool {
	explicit := strings.ToLower(strings.TrimSpace(getenv("SHELLUX_INTEGRATED_TERMINAL")))
	if explicit == "1" || explicit == "true" || explicit == "yes" {
		return true
	}
	program := strings.ToLower(strings.TrimSpace(getenv("TERM_PROGRAM")))
	if program == "vscode" || program == "cursor" || program == "zed" {
		return true
	}
	emulator := strings.ToLower(getenv("TERMINAL_EMULATOR"))
	return strings.Contains(emulator, "jetbrains") || strings.Contains(emulator, "jediterm")
}

// ResolvedTerminalMode combines the persisted preference, a session override,
// editor detection and terminal geometry. Invalid overrides fail closed so a
// typo cannot corrupt a small terminal's viewport.
func (c Config) ResolvedTerminalMode(columns, rows int) string {
	requested := normalizeName(os.Getenv("SHELLUX_MODE"))
	if requested == "" {
		requested = c.TerminalMode
	}
	if !ValidTerminalMode(requested) {
		return TerminalModeOff
	}
	if requested != TerminalModeAuto {
		return requested
	}
	if IntegratedTerminal() {
		return TerminalModeOff
	}
	if rows > 0 && rows < minimumRows {
		return TerminalModeOff
	}
	// A deliberate preset selection is already a layout decision. Preserve it
	// outside editors unless the viewport is too short to be safe at all.
	if c.ProfileSelection == "manual" && c.SelectedProfile != "" {
		return TerminalModeFull
	}
	if c.Animation == "clock" {
		return TerminalModeFull
	}
	if (columns > 0 && columns < compactColumns) || (rows > 0 && rows < compactRows) {
		return TerminalModeCompact
	}
	return TerminalModeFull
}

// EffectiveTerminalConfig applies the content profile required by the runtime
// mode without modifying the saved configuration.
func (c Config) EffectiveTerminalConfig(directory string, columns, rows int) (Config, string) {
	mode := c.ResolvedTerminalMode(columns, rows)
	if mode != TerminalModeCompact {
		return c.EffectiveProfile(directory, columns, rows), mode
	}
	compact := c.Clone()
	compact.ProfileSelection = "manual"
	compact.SelectedProfile = "minimal"
	compact.FocusUntil = ""
	compact.FocusMinutes = 0
	compact = compact.EffectiveProfile(directory, columns, rows)
	compact.Background = "default"
	return compact, mode
}
