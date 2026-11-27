package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/reathloo/shellux/internal/animation"
	"github.com/reathloo/shellux/internal/appupdate"
	"github.com/reathloo/shellux/internal/config"
	"github.com/reathloo/shellux/internal/doctor"
	"github.com/reathloo/shellux/internal/live"
	"github.com/reathloo/shellux/internal/locale"
	"github.com/reathloo/shellux/internal/playerui"
	"github.com/reathloo/shellux/internal/render"
	"github.com/reathloo/shellux/internal/settingsui"
	"github.com/reathloo/shellux/internal/systeminfo"
	"github.com/reathloo/shellux/internal/terminal"
	"github.com/reathloo/shellux/internal/theme"
	"github.com/reathloo/shellux/internal/themepack"
	"github.com/reathloo/shellux/internal/version"
)

func main() {
	if runCommand(os.Args[1:]) {
		return
	}

	showVersion := flag.Bool("version", false, "print the version")
	watch := flag.Bool("watch", false, "run a foreground live preview until interrupted")
	once := flag.Bool("once", false, "render the header once and exit")
	inPlace := flag.Bool("in-place", false, "update a reserved header without moving the shell cursor")
	reserveHeader := flag.Bool("reserve-header", false, "reserve fixed header rows for shell integration")
	clearScrollback := flag.Bool("clear-scrollback", false, "clear existing terminal scrollback before reserving the initial header")
	preserveContent := flag.Bool("preserve-content", false, "redraw reserved header without clearing terminal output")
	parentPID := flag.Int("parent-pid", 0, "stop watch mode when this parent process exits")
	interval := flag.Duration("interval", time.Second, "refresh interval in watch mode")
	animationName := flag.String("animation", config.Default().Animation, "animation to use ("+strings.Join(config.Animations(), ", ")+")")
	styleName := flag.String("style", config.Default().Style, "visual style to use ("+strings.Join(config.Styles(), ", ")+")")
	configPath := flag.String("config", "", "path to a JSON configuration file")
	flag.Parse()
	if *watch && *once {
		fmt.Fprintln(os.Stderr, "shellux: --watch and --once cannot be used together")
		os.Exit(2)
	}
	if *inPlace && !*watch {
		fmt.Fprintln(os.Stderr, "shellux: --in-place requires --watch")
		os.Exit(2)
	}
	if *reserveHeader && *watch {
		fmt.Fprintln(os.Stderr, "shellux: --reserve-header cannot be used with --watch")
		os.Exit(2)
	}
	if *clearScrollback && !*reserveHeader {
		fmt.Fprintln(os.Stderr, "shellux: --clear-scrollback requires --reserve-header")
		os.Exit(2)
	}
	if *preserveContent && !*reserveHeader {
		fmt.Fprintln(os.Stderr, "shellux: --preserve-content requires --reserve-header")
		os.Exit(2)
	}
	if *preserveContent && *clearScrollback {
		fmt.Fprintln(os.Stderr, "shellux: --preserve-content cannot be used with --clear-scrollback")
		os.Exit(2)
	}

	if *showVersion {
		fmt.Println(version.String())
		return
	}
	settings, err := loadSettings(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "shellux: load config: %v\n", err)
		os.Exit(2)
	}
	baseSettings := settings
	runtimeMode := settings.ResolvedTerminalMode(0, 0)
	if directory, err := os.Getwd(); err == nil {
		rows, columns, sizeErr := profileTerminalSize()
		if sizeErr == nil {
			settings, runtimeMode = settings.EffectiveTerminalConfig(directory, columns, rows)
		} else {
			settings = settings.EffectiveProfile(directory)
			runtimeMode = settings.ResolvedTerminalMode(0, 0)
		}
	}
	animationSet := false
	styleSet := false
	intervalSet := false
	flag.Visit(func(item *flag.Flag) {
		animationSet = animationSet || item.Name == "animation"
		styleSet = styleSet || item.Name == "style"
		intervalSet = intervalSet || item.Name == "interval"
	})
	if !animationSet {
		*animationName = settings.Animation
	}
	if !styleSet {
		*styleName = settings.Style
	}
	settings.Animation = *animationName
	baseSettings.Animation = *animationName
	if animationSet {
		if directory, err := os.Getwd(); err == nil {
			if rows, columns, sizeErr := profileTerminalSize(); sizeErr == nil {
				settings, runtimeMode = baseSettings.EffectiveTerminalConfig(directory, columns, rows)
			} else {
				settings = baseSettings.EffectiveProfile(directory)
				runtimeMode = baseSettings.ResolvedTerminalMode(0, 0)
			}
		}
	}
	if !intervalSet {
		*interval = settings.Interval()
	}
	if !isAnimation(*animationName) {
		fmt.Fprintf(os.Stderr, "shellux: unknown animation %q\n", *animationName)
		os.Exit(2)
	}
	var selectedAnimation animation.Animation = animation.ShelluxDefault{}
	if *animationName == "clock" {
		selectedAnimation = animation.Clock{}
	} else if *animationName != "shelluxdefault" {
		if p, err := themepack.LoadName(*animationName); err == nil {
			selectedAnimation = p
		} else {
			*styleName = "shelluxdefault"
			settings.Background = "#000000"
		}
	}
	if *styleName != *animationName {
		if _, ok := themepack.Lookup(*styleName); ok {
			if _, err := themepack.LoadName(*styleName); err != nil {
				*styleName = "shelluxdefault"
			}
		}
	}
	selectedStyle, err := theme.ByName(*styleName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "shellux: %v\n", err)
		os.Exit(2)
	}
	if settings.RuntimeProfile == "focus" {
		selectedStyle = theme.Focus()
	}
	if runtimeMode == config.TerminalModeCompact || runtimeMode == config.TerminalModeOff {
		selectedStyle = theme.Adaptive()
		settings.Background = "default"
	}
	if runtimeMode == config.TerminalModeOff && (*watch || *reserveHeader) {
		return
	}

	emitBackground(settings.Background)
	if *watch {
		watchHeader(*interval, settings, baseSettings, *inPlace, *parentPID, selectedAnimation, selectedStyle, locale.Resolve(settings.Language))
		return
	}

	snapshot, err := systeminfo.SnapshotInfoWithDisplay(settings.Visible)
	if err != nil {
		fmt.Fprintf(os.Stderr, "shellux: collect system information: %v\n", err)
		os.Exit(1)
	}
	var trends systeminfo.TrendRecorder
	snapshot.Trends = trends.Observe(snapshot)
	eye := animation.Frame(selectedAnimation, 0)
	if settings.RuntimeProfile == "minimal" {
		eye = "•"
	} else if settings.RuntimeProfile == "focus" {
		eye = render.FocusClock(baseSettings.FocusRemaining(time.Now()))
	} else if settings.Animation == "clock" {
		eye = render.Clock(time.Now())
	}
	layout := render.NewHeaderLayoutWithConfig(snapshot, eye, selectedStyle, settings, locale.Resolve(settings.Language))
	if *reserveHeader {
		if rows, columns, sizeErr := terminal.Size(os.Stdout.Fd()); sizeErr == nil {
			layout = layout.FitTerminal(columns, rows)
		}
		regions := []string{terminal.Region(layout.EyeRegion(), 1, 1, layout.EyeWidth)}
		if len(layout.Dashboard) > 0 {
			regions = append(regions, terminal.Region(layout.Dashboard, 1, layout.DashboardColumn, layout.DashboardWidth))
		}
		output := terminal.PinnedRegions(layout.Height(), regions...)
		if *preserveContent {
			output = terminal.PinnedRegionsPreservingContent(layout.Height(), regions...)
		}
		if *clearScrollback {
			output += terminal.EraseScrollback()
		}
		fmt.Print(output)
		return
	}
	fmt.Print(layout.String())
}

func runCommand(args []string) bool {
	if len(args) == 0 {
		return false
	}
	if strings.HasPrefix(args[0], "-") {
		return false
	}
	switch args[0] {
	case "update":
		if len(args) > 2 || (len(args) == 2 && args[1] != "--check" && args[1] != "--auto") {
			commandUsage("shellux update [--check]")
		}
		if len(args) == 2 && args[1] == "--auto" {
			runAutomaticUpdate()
			return true
		}
		client, err := appupdate.DefaultClient()
		if err != nil {
			commandError("update", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		install := len(args) == 1
		result, err := client.Run(ctx, version.Value, install)
		if err != nil {
			commandError("update", err)
		}
		if result.Updated {
			fmt.Printf("shellux: updated from v%s to v%s; open a new terminal tab to load the new shell integration\n", result.Current, result.Latest)
		} else if result.Latest == result.Current {
			fmt.Printf("shellux: v%s is already current\n", result.Current)
		} else if install {
			fmt.Printf("shellux: v%s is newer than the latest stable release v%s; no downgrade performed\n", result.Current, result.Latest)
		} else {
			fmt.Printf("shellux: stable update available: v%s → v%s; run 'shellux update' to install it\n", result.Current, result.Latest)
		}
		return true
	case "mouse":
		if len(args) != 3 {
			commandUsage("shellux mouse <column> <row>")
		}
		column, columnErr := strconv.Atoi(args[1])
		row, rowErr := strconv.Atoi(args[2])
		if columnErr != nil || rowErr != nil || column < 1 || row < 1 {
			commandUsage("shellux mouse <column> <row>")
		}
		if err := handleDashboardMouse(column, row); err != nil {
			fmt.Fprintf(os.Stderr, "shellux: Spotify control: %v\n", err)
			os.Exit(1)
		}
		return true
	case "spotify":
		if len(args) != 1 {
			commandUsage("shellux spotify")
		}
		if err := playerui.Run(); err != nil {
			commandError("open Spotify player", err)
		}
		return true
	case "profile":
		if len(args) != 2 || args[1] != "resolve" {
			commandUsage("shellux profile resolve")
		}
		settings, err := config.LoadDefault()
		if err != nil {
			commandError("resolve profile", err)
		}
		directory, err := os.Getwd()
		if err != nil {
			commandError("resolve profile", err)
		}
		rows, columns, sizeErr := profileTerminalSize()
		profile := settings.ActiveProfile(directory)
		if sizeErr == nil {
			profile = settings.ActiveProfile(directory, columns, rows)
		}
		if profile == "" {
			profile = "standard"
		}
		fmt.Println(profile)
		return true
	case "session":
		if len(args) != 2 || args[1] != "resolve" {
			commandUsage("shellux session resolve")
		}
		settings, err := config.LoadDefault()
		if err != nil {
			commandError("resolve terminal session", err)
		}
		rows, columns, sizeErr := profileTerminalSize()
		if sizeErr != nil {
			fmt.Println(settings.ResolvedTerminalMode(0, 0))
		} else {
			fmt.Println(settings.ResolvedTerminalMode(columns, rows))
		}
		return true
	case "settings":
		if len(args) != 1 {
			commandUsage("shellux settings (no additional arguments)")
		}
		code, settings, err := settingsui.Run()
		if err != nil {
			fmt.Fprintf(os.Stderr, "shellux: settings: %v\n", err)
		}
		if code == settingsui.Saved {
			emitSessionBackground(settings, settings.Background)
		}
		if code == settingsui.Uninstalled {
			fmt.Println("shellux: uninstalled; open a new terminal tab to finish")
			if os.Getenv("SHELLUX_DIAG_VERSION") != "" {
				os.Exit(code)
			}
			return true
		}
		if code != 0 {
			os.Exit(code)
		}
		return true
	case "background":
		if len(args) == 1 {
			settings, err := config.LoadDefault()
			if err != nil {
				commandError("read background", err)
			}
			color := settings.Background
			if color == "" {
				color = "default"
			}
			fmt.Printf("Background: %s\nColors: %s; or '#RRGGBB'\nUse 'shellux background default' to restore the terminal profile color.\n", config.DisplayBackground(color), strings.Join(config.BackgroundNames(), ", "))
			return true
		}
		if len(args) != 2 {
			commandUsage("shellux background <color>|default")
		}
		selected, path, err := saveAppearance("background", args[1])
		color := selected.Background
		if err != nil {
			commandError("set background", err)
		}
		applied := emitSessionBackground(selected, color)
		fmt.Printf("shellux: background %s saved to %s\n", color, path)
		if applied {
			fmt.Println("shellux: color request sent to terminal; unsupported terminals ignore it")
		}
		return true
	case "show":
		if len(args) == 1 {
			printMenu()
			return true
		}
		if args[1] == "set" || args[1] == "replace" {
			path, err := config.UpdateMenu(args[1], args[2:])
			if err != nil {
				commandError("change selection", err)
			}
			fmt.Printf("shellux: display settings saved to %s\n", path)
			return true
		}
		if len(args) != 3 && len(args) != 4 {
			commandUsage("shellux show <item> [bar|percent|value] on|off")
		}
		state := args[len(args)-1]
		if state != "on" && state != "off" {
			commandUsage("shellux show <item> [bar|percent|value] on|off")
		}
		part := ""
		if len(args) == 4 {
			part = args[2]
		}
		path, err := config.SetDisplay(args[1], part, state == "on")
		if err != nil {
			commandError("change display", err)
		}
		fmt.Printf("shellux: display settings saved to %s\n", path)
		return true
	case "menu":
		if len(args) == 1 || (len(args) == 2 && args[1] == "list") {
			printMenu()
			return true
		}
		if len(args) != 2 || args[1] != "reset" {
			commandUsage("shellux menu list|reset; use 'shellux show <item> on|off', 'shellux show replace <old> <new>', or 'shellux show set [items...]' to change entries")
		}
		path, err := config.UpdateMenu("reset", nil)
		if err != nil {
			commandError("reset menu", err)
		}
		fmt.Printf("shellux: menu saved to %s\n", path)
		return true
	case "theme":
		switch {
		case len(args) == 2 && args[1] == "new":
			commandUsage("shellux theme new <name>")
		case len(args) == 2 && args[1] == "delete":
			commandUsage("shellux theme delete <name>")
		case len(args) == 3 && args[1] == "new":
			name, path, err := config.SaveCurrentTheme(args[2])
			if err != nil {
				commandError("save theme", err)
			}
			fmt.Printf("shellux: custom theme %q saved to %s\n", name, path)
			return true
		case len(args) == 3 && args[1] == "delete":
			name, path, err := config.DeleteTheme(args[2])
			if err != nil {
				commandError("delete theme", err)
			}
			fmt.Printf("shellux: custom theme %q deleted from %s\n", name, path)
			return true
		case len(args) == 2:
			selected, path, err := saveAppearance("theme", args[1])
			if err != nil {
				commandError("set theme", err)
			}
			emitSessionBackground(selected, selected.Background)
			fmt.Printf("shellux: theme %q saved (animation: %s, style: %s, background: %s) to %s\n", args[1], selected.Animation, config.DisplayStyle(selected.Style), selected.Background, path)
			return true
		default:
			commandUsage("shellux theme <name>|default|random|new <name>|delete <name>")
		}
	case "themes":
		if len(args) != 1 {
			commandUsage("shellux themes")
		}
		themes, err := config.Themes()
		if err != nil {
			commandError("list themes", err)
		}
		fmt.Println("Available themes:")
		for _, saved := range themes {
			kind := "built-in"
			if _, ok := themepack.Lookup(saved.Name); ok {
				kind = "download"
				if themepack.IsInstalled(saved.Name) {
					kind = "installed"
				}
			}
			if saved.Custom {
				kind = "custom"
			}
			if saved.Name == "default" {
				kind = "default"
			}
			fmt.Printf("  %-12s %-9s animation: %-8s style: %-8s background: %s\n", saved.Name, "("+kind+")", saved.Animation, saved.Style, saved.Background)
		}
		return true
	case "style":
		if len(args) != 2 {
			commandUsage("shellux style <name>")
		}
		_, path, err := saveAppearance("style", args[1])
		if err != nil {
			commandError("set style", err)
		}
		fmt.Printf("shellux: style %q saved to %s\n", args[1], path)
		return true
	case "styles":
		if len(args) != 1 {
			commandUsage("shellux styles")
		}
		fmt.Printf("Available styles:\n  %s\n", strings.Join(config.Styles(), "\n  "))
		return true
	case "animation":
		if len(args) != 2 {
			commandUsage("shellux animation <name>")
		}
		_, path, err := saveAppearance("animation", args[1])
		if err != nil {
			commandError("set animation", err)
		}
		fmt.Printf("shellux: animation %q saved to %s\n", args[1], path)
		return true
	case "animations":
		if len(args) != 1 {
			commandUsage("shellux animations")
		}
		fmt.Printf("Available animations:\n  %s\n", strings.Join(config.Animations(), "\n  "))
		return true
	case "help":
		if len(args) != 1 {
			commandUsage("shellux help")
		}
		fmt.Print(commandHelp)
		return true
	case "status":
		if len(args) != 1 {
			commandUsage("shellux status")
		}
		settings, err := config.LoadDefault()
		if err != nil {
			commandError("read status", err)
		}
		themes, err := config.Themes()
		if err != nil {
			commandError("read status", err)
		}
		fmt.Print(statusReport(settings, themes))
		return true
	case "doctor":
		if len(args) != 1 {
			commandUsage("shellux doctor")
		}
		if !runDoctor() {
			os.Exit(1)
		}
		return true
	case "off", "on":
		if len(args) != 1 {
			commandUsage("shellux " + args[0])
		}
		commandError(args[0], fmt.Errorf("requires the sourced Zsh or Bash integration"))
	case "reload":
		commandError("reload", fmt.Errorf("requires the sourced Zsh or Bash integration"))
	case "exit":
		commandError("exit", fmt.Errorf("requires the sourced Zsh or Bash integration"))
	case "thermal":
		if len(args) != 2 || args[1] != "enable" {
			commandUsage("shellux thermal enable")
		}
		completed, err := systeminfo.EnableThermalAccess()
		if err != nil {
			commandError("enable thermal access", err)
		}
		if completed {
			if _, err := config.SetDisplay("thermal", "", true); err != nil {
				commandError("show thermal state", err)
			}
			fmt.Println("shellux: thermal access enabled and indicator shown")
		}
		return true
	}
	fmt.Fprintf(os.Stderr, "shellux: command not found: %q; run 'shellux help' for all commands\n", args[0])
	os.Exit(2)
	return true
}

func handleDashboardMouse(column, row int) error {
	settings, err := config.LoadDefault()
	if err != nil {
		return err
	}
	rows, columns, err := profileTerminalSize()
	if err != nil {
		return err
	}
	if directory, err := os.Getwd(); err == nil {
		settings = settings.EffectiveProfile(directory, columns, rows)
	}
	playback, err := systeminfo.PlaybackInfo()
	if err != nil || !playback.Available {
		return err
	}
	colors, err := theme.ByName(settings.Style)
	if err != nil {
		return err
	}
	eye := animation.Frame(animationByName(settings.Animation), 0)
	if settings.RuntimeProfile == "minimal" {
		eye = "•"
	} else if settings.RuntimeProfile == "focus" {
		eye = render.FocusClock(settings.FocusRemaining(time.Now()))
		colors = theme.Focus()
	} else if settings.Animation == "clock" {
		eye = render.Clock(time.Now())
	}
	layout := render.NewHeaderLayoutWithConfig(systeminfo.Snapshot{Playback: playback, Now: time.Now()}, eye, colors, settings, locale.Resolve(settings.Language)).FitTerminal(columns, rows)
	target, hit := layout.PlaybackTargetAt(column, row)
	if !hit {
		return nil
	}
	if target.IsSeek {
		return systeminfo.SeekPlayback(target.SeekTo)
	}
	return systeminfo.ControlPlayback(target.Action)
}

func dashboardHoverPosition(path string) (column, row int) {
	if path == "" {
		return 0, 0
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) > 32 || len(data) == 0 {
		return 0, 0
	}
	if _, err := fmt.Sscanf(string(data), "%d %d", &column, &row); err != nil || column < 1 || row != 1 {
		return 0, 0
	}
	return column, row
}

func emitBackground(color string) bool {
	if color == "" {
		return false
	}
	normalized, err := config.BackgroundColor(color)
	if err != nil {
		return false
	}
	if _, _, err := terminal.Size(os.Stdout.Fd()); err != nil {
		return false
	}
	fmt.Print(terminal.Background(normalized))
	return true
}

func emitSessionBackground(settings config.Config, color string) bool {
	mode := settings.ResolvedTerminalMode(0, 0)
	if rows, columns, err := profileTerminalSize(); err == nil {
		mode = settings.ResolvedTerminalMode(columns, rows)
	}
	if mode != config.TerminalModeFull {
		color = "default"
	}
	return emitBackground(color)
}

func printMenu() {
	settings, err := config.LoadDefault()
	if err != nil {
		commandError("read menu", err)
	}
	fmt.Print(menuReport(settings))
}

func menuReport(settings config.Config) string {
	var output strings.Builder
	fmt.Fprintln(&output, "Menu items (maximum 11 slots; battery + thermal and spotify + progress share slots):")
	state := func(key string) string {
		if config.Shown(settings.Visible, key) {
			return "on"
		}
		return "off"
	}
	for _, entry := range settings.OrderedMenuEntries() {
		fmt.Fprintf(&output, "  %-16s %s", entry.Name, state(entry.Key))
		for _, part := range entry.Parts {
			fmt.Fprintf(&output, "  %s: %s", part, state(entry.Key+"."+part))
		}
		fmt.Fprintln(&output)
	}
	return output.String()
}

const commandHelp = `Shellux commands:
  shellux settings               visual settings menu (interactive terminal)
                                  Menu layouts: saved and preset layouts, automatic or manual
                                  Tab: focus, arrows: select, Space: toggle
                                  M: move mode; Up/Down: section/item
                                  Left/Right: component, Enter: done
                                  Shift+Left/Right: move selected switch directly
                                  Mouse/touchpad: click controls, scroll lists
                                  Ctrl+S: save and reload header (clear scrollback)
                                  Esc: cancel, Ctrl+C: discard
  shellux                         redraw the fixed header
  shellux reload                  restart the live header
  shellux off                     hide the header in this terminal tab
  shellux on                      restore the header in this terminal tab
  shellux status                  show current theme and refresh settings
  shellux session resolve         show full, compact or off for this terminal
  shellux doctor                  check setup and renderer state
  shellux update                  install the latest verified stable release
  shellux update --check          check without installing
  shellux spotify                 open interactive Spotify controls
  shellux exit                    exit the current shell

  shellux theme <name>            set matching animation, style and background
  shellux theme default           restore the default theme
  shellux theme random            random animation/style with matching background
  shellux theme new <name>        save animation, style and background as a theme
  shellux theme delete <name>     delete a custom theme
  shellux themes                  list built-in and custom themes

  shellux style <name>            change only the menu style
  shellux styles                  list styles
  shellux animation <name>        change only the animation
  shellux animations              list animations

  shellux background <color>      set named or '#RRGGBB' background (OSC 11 terminals)
  shellux background default      restore the terminal profile background
  shellux background              show saved background and available colors

  shellux show                    list entry and component visibility
  shellux show <item> on|off       show or hide a whole entry
  shellux show <item> <part> on|off toggle a component (see shellux show)
  shellux show date timezone on    show the local timezone name
  shellux show date utc on         show the current UTC offset
  shellux show battery remaining on show estimated battery runtime
  shellux show cpu top on          show the process with the highest CPU average
  shellux show ram pressure on     show memory pressure
  shellux show status connection on show the connection type
  shellux show status name on      show the network name, when available
  shellux show traffic upload on   show upload rate within traffic
  shellux show traffic download off hide download rate within traffic
  shellux show traffic latency on  show gateway ping within traffic

  shellux show replace <old> <new> exchange two entries
  shellux show set [items...]      select only these entries (empty hides all)

  shellux menu list               list available and selected menu items
  shellux menu reset              restore the default selection
  shellux thermal enable          authorize and show the macOS thermal state
`

func runAutomaticUpdate() {
	settings, err := config.LoadDefault()
	if err != nil || !settings.AutomaticUpdates {
		return
	}
	client, err := appupdate.DefaultClient()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := client.Auto(ctx, version.Value); err != nil {
		return
	}
	store, err := themepack.DefaultStore()
	if err != nil {
		return
	}
	catalog, err := store.Refresh(ctx)
	if err != nil {
		return
	}
	_, _ = store.UpdateInstalled(ctx, catalog)
}

func statusReport(settings config.Config, themes []config.ThemeInfo) string {
	matching := make([]string, 0)
	for _, candidate := range themes {
		if candidate.Animation == settings.Animation && candidate.Style == config.DisplayStyle(settings.Style) && candidate.Background == settings.Background {
			matching = append(matching, candidate.Name)
		}
	}
	sort.Strings(matching)
	themeName := "custom combination"
	if len(matching) > 0 {
		themeName = strings.Join(matching, ", ")
	}
	resolvedMode := settings.ResolvedTerminalMode(0, 0)
	if rows, columns, err := profileTerminalSize(); err == nil {
		resolvedMode = settings.ResolvedTerminalMode(columns, rows)
	}
	return fmt.Sprintf("Theme match:     %s\nAnimation:       %s\nStyle:           %s\nBackground:      %s\nTerminal mode:   %s (current: %s)\nMetrics refresh: %s\nAnimation frame: %s\n",
		themeName, settings.Animation, config.DisplayStyle(settings.Style), config.DisplayBackground(settings.Background), settings.TerminalMode, resolvedMode, settings.RefreshInterval, animationByName(settings.Animation).Interval())
}

func runDoctor() bool {
	return doctorReport(os.Stdout, doctor.Scan(context.Background()))
}

func doctorReport(out io.Writer, checks []doctor.Check) bool {
	ok := true
	if executable, err := os.Executable(); err == nil {
		fmt.Fprintf(out, "Binary:      OK (%s)\n", executable)
	} else {
		fmt.Fprintf(out, "Binary:      ERROR (%v)\n", err)
		ok = false
	}
	path, err := config.DefaultPath()
	if err != nil {
		fmt.Fprintf(out, "Config:      ERROR (%v)\n", err)
		ok = false
	} else if _, err := config.LoadDefault(); err != nil {
		fmt.Fprintf(out, "Config:      ERROR (%s: %v)\n", path, err)
		ok = false
	} else if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(out, "Config:      OK (built-in defaults; no config file)")
	} else {
		fmt.Fprintf(out, "Config:      OK (%s)\n", path)
	}
	for _, check := range checks {
		state := strings.ToUpper(check.State)
		fmt.Fprintf(out, "%-12s %s (%s)\n", doctorCheckLabel(check.Key)+":", state, check.Detail)
		if check.State != "ok" {
			ok = false
		}
	}
	shell := os.Getenv("SHELLUX_DIAG_SHELL")
	if shell != "zsh" && shell != "bash" {
		fmt.Fprintln(out, "Integration: not detected; source shell/shellux.zsh or shell/shellux.bash")
		return false
	}
	fmt.Fprintf(out, "Integration: OK (%s)\n", shell)
	if os.Getenv("SHELLUX_DIAG_ENABLED") == "0" {
		fmt.Fprintln(out, "Header:      off in this terminal tab")
	} else if os.Getenv("SHELLUX_DIAG_WATCH") == "1" {
		fmt.Fprintln(out, "Renderer:    OK (running before diagnostics; paused for output)")
	} else if os.Getenv("SHELLUX_DIAG_WATCH") == "paused" {
		fmt.Fprintln(out, "Renderer:    paused for normal command output")
	} else {
		fmt.Fprintln(out, "Renderer:    not running before diagnostics")
		ok = false
	}
	return ok
}

func doctorCheckLabel(key string) string {
	switch key {
	case doctor.Integration:
		return "Files"
	case doctor.Themes:
		return "Themes"
	case doctor.Permissions:
		return "Permissions"
	case doctor.Watchers:
		return "Watchers"
	default:
		return key
	}
}

func commandUsage(usage string) {
	fmt.Fprintf(os.Stderr, "usage: %s\nrun 'shellux help' for all commands\n", usage)
	os.Exit(2)
}

func commandError(action string, err error) {
	fmt.Fprintf(os.Stderr, "shellux: %s: %v\n", action, err)
	fmt.Fprintln(os.Stderr, "run 'shellux help' for all commands")
	os.Exit(2)
}

func loadSettings(path string) (config.Config, error) {
	if path != "" {
		return config.Load(path)
	}
	return config.LoadDefault()
}

func profileTerminalSize() (rows, columns int, err error) {
	if rows, columns, err = terminal.Size(os.Stdout.Fd()); err == nil {
		return rows, columns, nil
	}
	tty, openErr := os.Open("/dev/tty")
	if openErr != nil {
		return 0, 0, err
	}
	defer tty.Close()
	return terminal.Size(tty.Fd())
}

func animationByName(name string) animation.Animation {
	if name == "clock" {
		return animation.Clock{}
	}
	if name != "shelluxdefault" {
		if p, err := themepack.LoadName(name); err == nil {
			return p
		}
	}
	return animation.ShelluxDefault{}
}

func isAnimation(name string) bool {
	for _, animationName := range config.Animations() {
		if name == animationName {
			return true
		}
	}
	return false
}

func watchHeader(interval time.Duration, settings, baseSettings config.Config, inPlace bool, parentPID int, selectedAnimation animation.Animation, selectedStyle theme.Theme, language locale.Language) {
	hoverFile := os.Getenv("SHELLUX_HOVER_FILE")
	visible := settings.Visible
	metricsProfile := settings.RuntimeProfile
	baseStyle, _ := theme.ByName(baseSettings.Style)
	runtimeMode := config.TerminalModeFull
	var profileMu sync.RWMutex
	signalContext, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(signalContext)
	defer cancel()
	reservedHeight := 0
	if inPlace {
		defer func() {
			fmt.Fprint(os.Stdout, terminal.UnpinHeader(reservedHeight))
		}()
	}
	resizeEvents := make(chan os.Signal, 1)
	if inPlace {
		signal.Notify(resizeEvents, syscall.SIGWINCH)
		defer signal.Stop(resizeEvents)
	}
	if parentPID > 0 {
		go cancelWhenProcessExits(ctx, cancel, parentPID)
	}

	frame := 0
	lastClock := ""
	lastMarqueeStep := render.SpotifyMarqueeStep(time.Now())
	lastDashboardWidth := 0
	lastHoveredTitleColumn := 0
	var snapshot systeminfo.Snapshot
	snapshotCaptured := false
	snapshotPending := false // Protected by snapshotMu; render the first capture once.
	var trends systeminfo.TrendRecorder
	var snapshotMu sync.RWMutex
	columns := 0
	rows := 0
	directory, _ := os.Getwd()
	sizeInitialized := false
	refreshSize := func() bool {
		if updatedRows, updatedColumns, err := terminal.Size(os.Stdout.Fd()); err == nil {
			changed := (columns > 0 && updatedColumns != columns) || (rows > 0 && updatedRows != rows)
			rows = updatedRows
			columns = updatedColumns
			if changed || !sizeInitialized {
				previousProfile := settings.RuntimeProfile
				previousMode := runtimeMode
				settings, runtimeMode = baseSettings.EffectiveTerminalConfig(directory, columns, rows)
				if previousProfile == "focus" && settings.RuntimeProfile != "focus" {
					selectedStyle = baseStyle
				}
				if runtimeMode == config.TerminalModeCompact || runtimeMode == config.TerminalModeOff {
					selectedStyle = theme.Adaptive()
					settings.Background = "default"
				} else if previousMode != runtimeMode {
					selectedStyle = baseStyle
				}
				if previousMode != runtimeMode {
					emitBackground(settings.Background)
				}
				profileMu.Lock()
				visible = settings.Visible
				metricsProfile = settings.RuntimeProfile
				profileMu.Unlock()
				sizeInitialized = true
			}
			return changed
		}
		return false
	}
	refreshSize()
	refreshFocus := func() bool {
		if settings.RuntimeProfile != "focus" || baseSettings.ActiveProfile(directory, columns, rows) == "focus" {
			return false
		}
		settings = baseSettings.EffectiveProfile(directory, columns, rows)
		profileMu.Lock()
		visible = settings.Visible
		metricsProfile = settings.RuntimeProfile
		profileMu.Unlock()
		selectedStyle = baseStyle
		emitBackground(settings.Background)
		return true
	}
	layoutForFrame := func() render.HeaderLayout {
		if runtimeMode == config.TerminalModeOff {
			return render.HeaderLayout{}
		}
		snapshotMu.RLock()
		currentSnapshot := snapshot
		snapshotMu.RUnlock()
		if settings.RuntimeProfile != "snapshot" {
			currentSnapshot.Now = time.Now()
		}
		eye := animation.Frame(selectedAnimation, frame)
		if settings.RuntimeProfile == "minimal" {
			if frame%2 == 0 {
				eye = "•"
			} else {
				eye = "·"
			}
		} else if settings.RuntimeProfile == "focus" {
			eye = render.FocusClock(baseSettings.FocusRemaining(time.Now()))
		} else if settings.Animation == "clock" {
			eye = render.Clock(currentSnapshot.Now)
		}
		layout := render.NewHeaderLayoutWithConfig(currentSnapshot, eye, selectedStyle, settings, language)
		if inPlace {
			layout = layout.FitTerminal(columns, rows)
		}
		if settings.RuntimeProfile != "snapshot" {
			column, row := dashboardHoverPosition(hoverFile)
			layout = layout.HoverTitle(column, row)
		}
		return layout
	}
	renderCompleteHeader := func(layout render.HeaderLayout) string {
		if settings.RuntimeProfile == "focus" || settings.Animation == "clock" {
			lastClock = strings.Join(layout.Eye, "\n")
		}
		clearHeight := max(reservedHeight, layout.Height())
		output := terminal.MaintainHeader(layout.Height()) + terminal.ClearRows(clearHeight)
		if layout.Height() == 0 {
			output += terminal.ReleaseHeader()
		}
		output += terminal.Region(layout.EyeRegion(), 1, 1, layout.EyeWidth)
		output += headerGutter(layout)
		if len(layout.Dashboard) > 0 {
			output += terminal.Region(layout.Dashboard, 1, layout.DashboardColumn, layout.DashboardWidth)
		}
		lastDashboardWidth = layout.DashboardWidth
		lastHoveredTitleColumn = layout.HoveredTitleColumn
		reservedHeight = layout.Height()
		return output
	}
	dashboardRegion := func(layout render.HeaderLayout) string {
		width := max(lastDashboardWidth, layout.DashboardWidth)
		lastDashboardWidth = layout.DashboardWidth
		return terminal.Region(layout.Dashboard, 1, layout.DashboardColumn, width)
	}
	runner := live.Runner{
		AnimationInterval: selectedAnimation.Interval(),
		MetricsInterval:   interval,
		Output:            os.Stdout,
		UpdateMetrics: func() error {
			profileMu.RLock()
			currentVisible := visible
			currentProfile := metricsProfile
			profileMu.RUnlock()
			if currentProfile == "snapshot" && snapshotCaptured {
				return nil
			}
			updated, err := systeminfo.SnapshotInfoWithDisplay(currentVisible)
			if err != nil {
				return err
			}
			updated.Trends = trends.Observe(updated)
			snapshotMu.Lock()
			snapshot = updated
			snapshotPending = currentProfile == "snapshot"
			snapshotMu.Unlock()
			snapshotCaptured = currentProfile == "snapshot"
			return nil
		},
		AdvanceAnimation: func() {
			if settings.RuntimeProfile != "snapshot" && settings.RuntimeProfile != "focus" && settings.Animation != "clock" {
				frame++
			}
		},
		RenderInitial: func() (string, error) {
			layout := layoutForFrame()
			snapshotMu.Lock()
			snapshotPending = false
			snapshotMu.Unlock()
			lastMarqueeStep = render.SpotifyMarqueeStep(time.Now())
			lastDashboardWidth = layout.DashboardWidth
			lastHoveredTitleColumn = layout.HoveredTitleColumn
			if settings.RuntimeProfile == "focus" || settings.Animation == "clock" {
				lastClock = strings.Join(layout.Eye, "\n")
			}
			reservedHeight = layout.Height()
			if inPlace {
				return terminal.MaintainHeader(layout.Height()) +
					terminal.Region(layout.EyeRegion(), 1, 1, layout.EyeWidth) +
					headerGutter(layout) +
					dashboardRegion(layout), nil
			}
			return terminal.FullScreen(layout.String()), nil
		},
		RenderAnimation: func() (string, error) {
			resized := inPlace && refreshSize()
			focusEnded := refreshFocus()
			if settings.RuntimeProfile == "snapshot" && !resized && !focusEnded {
				return "", nil
			}
			layout := layoutForFrame()
			if resized || focusEnded {
				return renderCompleteHeader(layout), nil
			}
			marqueeStep := render.SpotifyMarqueeStep(time.Now())
			marqueeChanged := layout.MarqueeActive && marqueeStep != lastMarqueeStep
			lastMarqueeStep = marqueeStep
			hoverChanged := layout.HoveredTitleColumn != lastHoveredTitleColumn
			lastHoveredTitleColumn = layout.HoveredTitleColumn
			if settings.RuntimeProfile == "focus" || settings.Animation == "clock" {
				clock := strings.Join(layout.Eye, "\n")
				eyeChanged := clock != lastClock
				if !eyeChanged && !marqueeChanged && !hoverChanged {
					return "", nil
				}
				lastClock = clock
				prefix := ""
				if inPlace {
					prefix = terminal.MaintainHeader(layout.Height())
				}
				if eyeChanged {
					prefix += terminal.Region(layout.EyeRegion(), 1, 1, layout.EyeWidth)
				}
				if marqueeChanged && !layout.Stacked() {
					prefix += dashboardRegion(layout)
				} else if hoverChanged && !layout.Stacked() && len(layout.Dashboard) > 0 {
					prefix += terminal.Region(layout.Dashboard[:1], 1, layout.DashboardColumn, layout.DashboardWidth)
				}
				return prefix, nil
			}
			prefix := ""
			if inPlace {
				prefix = terminal.MaintainHeader(layout.Height())
			}
			if settings.RuntimeProfile == "minimal" {
				return prefix + dashboardRegion(layout), nil
			}
			output := prefix + terminal.Region(layout.EyeRegion(), 1, 1, layout.EyeWidth) + headerGutter(layout)
			if marqueeChanged {
				output += dashboardRegion(layout)
			} else if hoverChanged && len(layout.Dashboard) > 0 {
				output += terminal.Region(layout.Dashboard[:1], 1, layout.DashboardColumn, layout.DashboardWidth)
			}
			return output, nil
		},
		RenderMetrics: func() (string, error) {
			resized := inPlace && refreshSize()
			focusEnded := refreshFocus()
			snapshotMu.Lock()
			captureReady := snapshotPending
			snapshotPending = false
			snapshotMu.Unlock()
			if settings.RuntimeProfile == "snapshot" && !resized && !focusEnded && !captureReady {
				return "", nil
			}
			layout := layoutForFrame()
			lastHoveredTitleColumn = layout.HoveredTitleColumn
			if resized || focusEnded || (settings.RuntimeProfile == "snapshot" && captureReady) {
				return renderCompleteHeader(layout), nil
			}
			prefix := ""
			if inPlace {
				prefix = terminal.MaintainHeader(layout.Height())
			}
			if layout.Stacked() {
				lastClock = strings.Join(layout.Eye, "\n")
				return prefix + terminal.Region(layout.EyeRegion(), 1, 1, layout.EyeWidth), nil
			}
			return prefix + headerGutter(layout) + dashboardRegion(layout), nil
		},
		ResizeEvents: resizeEvents,
		RenderResize: func() (string, error) {
			refreshSize()
			refreshFocus()
			layout := layoutForFrame()
			return renderCompleteHeader(layout), nil
		},
	}
	if err := runner.Run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "shellux: refresh header: %v\n", err)
	}
}

func headerGutter(layout render.HeaderLayout) string {
	if len(layout.Dashboard) == 0 {
		return ""
	}
	width := layout.DashboardColumn - layout.EyeWidth - 1
	if width < 1 {
		return ""
	}
	return terminal.Region([]string{""}, 1, layout.EyeWidth+1, width)
}

func cancelWhenProcessExits(ctx context.Context, cancel context.CancelFunc, processID int) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := syscall.Kill(processID, 0); err != nil {
				cancel()
				return
			}
		}
	}
}

// Downloads finish before the existing editor performs its conflict check/write.
func saveAppearance(field, value string) (config.Config, string, error) {
	session, err := config.OpenEditor()
	if err != nil {
		return config.Config{}, "", err
	}
	draft := session.Config.Clone()
	if field == "theme" {
		_, err = draft.ApplyTheme(value)
	} else {
		err = draft.ChangeAppearance(field, value)
	}
	if err != nil {
		return draft, "", err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := draft.EnsurePackages(ctx); err != nil {
		return draft, "", err
	}
	if err := session.Save(draft); err != nil {
		return draft, "", err
	}
	path, err := config.DefaultPath()
	return draft, path, err
}
