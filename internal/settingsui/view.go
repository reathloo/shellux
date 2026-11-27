package settingsui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/reathloo/shellux/internal/animation"
	"github.com/reathloo/shellux/internal/config"
	"github.com/reathloo/shellux/internal/locale"
	"github.com/reathloo/shellux/internal/render"
)

var sections = []string{"Menu items", "Menu layouts", "Themes", "Appearance", "General", "Doctor"}

func fit(s string, width int) string { return ansi.Truncate(s, max(0, width), "…") }
func line(s string, width int) string {
	s = fit(s, width)
	return s + strings.Repeat(" ", max(0, width-lipgloss.Width(s)))
}
func wrapped(s string, width, height int) string {
	lines := strings.Split(ansi.Wrap(s, max(1, width), ""), "\n")
	if len(lines) > height {
		lines = lines[:height]
		lines[height-1] = fit(lines[height-1], max(1, width-1)) + "…"
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	for i := range lines {
		lines[i] = line(lines[i], width)
	}
	return strings.Join(lines, "\n")
}
func window(length, selected, height int) (int, int) {
	start := max(0, selected-height+1)
	start = min(start, max(0, length-height))
	return start, min(length, start+height)
}
func (m *model) View() tea.View {
	defer m.endRowsFrame()
	width, height := max(1, m.width), max(1, m.height)
	styles := m.styles()
	var block string
	if m.small() {
		text := m.tr("Shellux · Settings\n\nResize the window to at least 64 × 18.\nYour changes are preserved.\nEsc: cancel · Ctrl+C: discard")
		if m.modal != nil && m.modal.kind == "confirm" && m.modal.action == "cancel" {
			a, b := m.tr("[Keep editing]"), m.tr("[Discard]")
			if m.modal.selected == 0 {
				a = styles.focused.Render(a)
			} else {
				b = styles.focused.Render(b)
			}
			text = m.tr("Unsaved changes\n\n") + a + "\n" + b + m.tr("\n←/→: select · Enter: confirm · Esc: back")
		}
		block = wrapped(text, max(1, min(60, width-2)), min(height, 7))
	} else {
		bw, bh := min(96, width-2), min(30, height-2)
		if m.modal != nil && m.modal.kind == "select" && m.modal.field == "animation" {
			bh = min(36, height-2)
		}
		iw := bw - 4
		body := ""
		if m.modal != nil {
			body = m.dialogView(iw, bh-2, styles)
		} else {
			body = m.mainView(iw, bh-2, styles)
		}
		block = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(styles.border).Padding(0, 1).Render(body)
	}
	content := lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, block)
	v := tea.NewView(content)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "Shellux"
	if m.previewBackground != "default" {
		v.BackgroundColor = lipgloss.Color(m.previewBackground)
	}
	return v
}

func (m *model) mainView(width, height int, styles uiStyles) string {
	accent, muted, focused, normal := styles.accent, styles.muted, styles.focused, styles.normal
	bodyHeight := height - 9
	rw := width - 21
	nav := make([]string, bodyHeight)
	content := make([]string, bodyHeight)
	for i := range nav {
		nav[i] = line("", 18)
		content[i] = line("", rw)
	}
	navStart, navEnd := window(len(sections), m.section, min(bodyHeight, len(sections)))
	for i := navStart; i < navEnd; i++ {
		name := sections[i]
		prefix := "  "
		if i == m.section {
			prefix = "› "
		}
		text := line(prefix+m.tr(name), 18)
		if i == m.section {
			if m.focus == 0 {
				text = focused.Render(text)
			} else {
				text = styles.heading(text, i*3)
			}
		} else {
			text = styles.secondary.Render(text)
		}
		nav[i-navStart] = text
	}
	if bodyHeight > len(sections)+1 {
		nav[len(sections)+1] = muted.Render(line(fmt.Sprintf(m.tr("%d / 11 slots"), config.MenuSlots(m.draft.Visible)), 18))
	}
	if bodyHeight > len(sections)+3 {
		state := m.tr("Saved")
		if m.dirty() {
			state = m.tr("Unsaved")
		}
		nav[len(sections)+3] = muted.Render(line(state, 18))
	}
	rows := m.rows()
	selected := min(m.cursors[m.section], len(rows)-1)
	start, end := window(len(rows), selected, bodyHeight)
	for i := start; i < end; i++ {
		r := rows[i]
		isFocus := m.focus == 1 && i == selected
		text := ""
		if r.heading {
			prefix := "  "
			if i == selected {
				prefix = "› "
			}
			text = styles.heading(prefix+"▾ "+m.tr(r.label), i*3)
			if isFocus {
				text = focused.Render(line(text, rw))
			}
		} else if r.action == "toggle" {
			text = m.switchRow(r, i == selected, isFocus, rw, styles)
		} else {
			prefix := "  "
			if i == selected {
				prefix = "› "
			}
			text = prefix + m.tr(r.label)
			if r.value != "" && r.action != "theme" && r.action != "preset" && r.action != "profile" {
				value := r.value
				if r.action == "language" || m.section == doctorSection {
					value = m.tr(value)
				}
				text += "  · " + value
			}
			if r.color != "" && r.color != "default" {
				text += " " + lipgloss.NewStyle().Foreground(lipgloss.Color(r.color)).Render("██")
			}
			if isFocus {
				text = focused.Render(line(text, rw))
			} else {
				text = normal.Render(text)
			}
		}
		content[i-start] = line(text, rw)
	}
	if m.section == presetsSection {
		content = m.layoutColumns(rows, selected, bodyHeight, rw, styles)
		start, end = 0, len(rows)
	}
	body := make([]string, bodyHeight)
	for i := range body {
		body[i] = nav[i] + muted.Render(" │ ") + content[i]
	}
	title := m.tr("SHELLUX  ·  Settings")
	if bodyHeight <= 6 {
		title += fmt.Sprintf(m.tr("  ·  %d/11 slots"), config.MenuSlots(m.draft.Visible))
	}
	if start > 0 || end < len(rows) {
		title += fmt.Sprintf("  ·  %d–%d / %d", start+1, end, len(rows))
	}
	selectedRow := rows[selected]
	description := m.tr(selectedRow.description)
	if m.section == 0 && m.focus == 1 && selectedRow.action == "toggle" {
		part := ""
		if m.part >= 2 {
			part = selectedRow.entry.Parts[m.part-2]
		}
		description = m.menuHelp(selectedRow.entry.Key, part)
	}
	status := m.tr("Changes are applied only when you save.")
	if m.section == appearanceSection {
		status = m.tr("Preview is immediate; changes are saved only when you save.")
	}
	if m.section == doctorSection {
		status = m.tr("Doctor repairs run immediately after confirmation.")
	}
	if m.notice != "" {
		description = m.tr(m.notice)
		status = m.tr("Notice")
	}
	save, cancel := normal.Render(m.tr("[ Save ]")), normal.Render(m.tr("[ Cancel ]"))
	if m.focus == 2 {
		save = focused.Render(m.tr("[ Save ]"))
	}
	if m.focus == 3 {
		cancel = focused.Render(m.tr("[ Cancel ]"))
	}
	help := m.tr("Tab / Shift+Tab: focus · ↑/↓: select · Enter: open")
	if m.moveMode {
		help = m.tr("Enter/Esc: done · ↑/↓: item/section · ←/→: switch")
	} else if m.focus == 1 && m.section == 0 {
		switch {
		case selectedRow.action == "group":
			help = m.tr("M: move section · ↑/↓: select")
		case selectedRow.action == "toggle" && m.part == 0:
			help = m.tr("M: move item · →: switches · Space: toggle")
		case selectedRow.action == "toggle" && m.part == 1:
			help = m.tr("Space: toggle · ←/→: select · M: move item")
		case selectedRow.action == "toggle":
			help = m.tr("Shift+←/→: move switch · Space: toggle · M: move item")
		}
	}
	if m.focus == 1 && m.section == presetsSection {
		help = m.tr("←/→: column · ↑/↓: layout · Enter: select · Delete: remove")
	}
	if m.focus == 1 && m.section == themesSection {
		help = m.tr("↑/↓: theme · Enter: apply · F: favorite · U: uninstall")
	}
	if m.focus == 1 && m.section == doctorSection {
		help = m.tr("↑/↓: check · Enter: scan or repair · Esc: back")
	}
	return strings.Join([]string{
		line(styles.heading(title, 0), width), line("", width), strings.Join(body, "\n"), line("", width),
		muted.Render(wrapped(description, width, 2)), line(accent.Render(status), width), line(save+"  "+cancel, width),
		muted.Render(line(help, width)), muted.Render(line(m.tr("Ctrl+S: save · Esc: cancel · Ctrl+C: discard"), width)),
	}, "\n")
}

func (m *model) layoutColumns(rows []row, selected, height, width int, styles uiStyles) []string {
	content := make([]string, height)
	leftWidth := (width - 2) / 2
	rightWidth := width - leftWidth - 2
	leftEnd := 2 + len(m.draft.MenuPresetOptions())
	left, right := rows[1:leftEnd], rows[leftEnd:]
	render := func(r row, chosen bool, size int) string {
		prefix := "  "
		if chosen {
			prefix = "› "
		}
		value := prefix + m.tr(r.label)
		if r.action == "profile-selection" {
			value += "  · " + r.value
		}
		if chosen && m.focus == 1 {
			return styles.focused.Render(line(value, size))
		}
		return styles.normal.Render(line(value, size))
	}
	content[0] = render(rows[0], selected == 0, width)
	if height == 1 {
		return content
	}
	content[1] = line(styles.secondary.Render(m.tr("Saved layouts")), leftWidth) + "  " + line(styles.secondary.Render(m.tr("Preset layouts")), rightWidth)
	visible := height - 2
	leftSelected, rightSelected := 0, 0
	if selected > 0 && selected < leftEnd {
		leftSelected = selected - 1
	} else if selected >= leftEnd {
		rightSelected = selected - leftEnd
	}
	leftStart, _ := window(len(left), leftSelected, visible)
	rightStart, _ := window(len(right), rightSelected, visible)
	for i := 0; i < visible; i++ {
		leftLine, rightLine := line("", leftWidth), line("", rightWidth)
		if index := leftStart + i; index < len(left) {
			leftLine = render(left[index], selected == index+1, leftWidth)
		}
		if index := rightStart + i; index < len(right) {
			rightLine = render(right[index], selected == index+leftEnd, rightWidth)
		}
		content[i+2] = leftLine + "  " + rightLine
	}
	return content
}

func (m *model) switchRow(r row, selectedRow, focus bool, width int, styles uiStyles) string {
	focused, normal := styles.focused, styles.normal
	prefix := "  "
	if selectedRow {
		prefix = "› "
	}
	label := prefix + fmt.Sprintf("%-8s", m.tr(r.label))
	text := ""
	if focus && m.part == 0 {
		text = focused.Underline(true).Render(label)
	} else {
		text = styles.secondary.Render(label)
	}
	masterLabel := m.tr("Enabled")
	if len(r.entry.Parts) == 0 {
		masterLabel += " · " + m.entryPreview(r.entry.Key)
	}
	labels := []string{masterLabel}
	keys := []string{r.entry.Key}
	for _, p := range r.entry.Parts {
		keys = append(keys, r.entry.Key+"."+p)
		labels = append(labels, m.componentPreview(r.entry.Key, p))
	}
	// Scroll controls horizontally in narrow windows, keeping the focused one
	// completely visible. Its semantic name remains in the help area.
	start, end := m.switchWindow(labels, width, lipgloss.Width(text), focus)
	if start > 0 {
		text += "‹"
	} else {
		text += " "
	}
	for i := start; i < end; i++ {
		key := keys[i]
		check := "[ ]"
		if config.Shown(m.draft.Visible, key) {
			check = "[✓]"
		}
		cell := check + " " + labels[i]
		if focus && m.part > 0 && i == m.part-1 {
			cell = focused.Underline(true).Render(cell)
		} else {
			cell = normal.Render(cell)
		}
		text += cell + " "
	}
	if end < len(keys) {
		text += "›"
	}
	return text
}

func (m *model) switchWindow(labels []string, width, labelWidth int, focus bool) (int, int) {
	selected := 0
	if focus && m.part > 0 {
		selected = min(m.part-1, len(labels)-1)
	}
	start, end := selected, selected+1
	available := width - labelWidth - 2
	used := lipgloss.Width(labels[selected]) + 5
	for start > 0 && used+lipgloss.Width(labels[start-1])+5 <= available {
		start--
		used += lipgloss.Width(labels[start]) + 5
	}
	for end < len(labels) && used+lipgloss.Width(labels[end])+5 <= available {
		used += lipgloss.Width(labels[end]) + 5
		end++
	}
	return start, end
}

func (m *model) entryPreview(entry string) string {
	switch entry {
	case "platform":
		return "macOS · arm64 · Mac"
	case "shell":
		return "zsh · Terminal"
	case "uptime":
		return "2h 5m"
	case "date":
		return m.componentPreview(entry, "value")
	case "hostname":
		return "MacBook"
	case "network-status":
		return m.tr("Connected") + " · Wi-Fi"
	case "network-traffic":
		return "↑1.4 · ↓8.2 MB/s"
	case "packet-loss":
		return "8% · 1/12 " + m.tr("lost")
	case "ip":
		return "192.168.1.24"
	case "cpu":
		return "████░░░░ 42%"
	case "cores":
		return "8 " + m.tr("cores") + " · 42%"
	case "ram":
		return "██████░░ 6.8 GiB"
	case "load-average":
		return "1m 1.92 · 5m 1.48 · 15m 1.20"
	case "swap":
		return "2.0 / 5.1 GB · 39%"
	case "gpu":
		return "Apple M1 · 7 " + m.tr("cores")
	case "volume":
		return "██████░░ 179/245G"
	case "disk-io":
		return "R 1.4 MB/s · W 0.8 MB/s"
	case "battery":
		return "42% ⚡"
	case "temperature":
		return m.tr("Normal")
	case "directory":
		return "~/dev/shellux"
	case "git-branch":
		return "main · repo shellux"
	case "git-sync":
		return "↑2 · ↓1"
	case "runtimes":
		return "Go 1.25 · Node 22"
	case "dev-context":
		return "Docker default · K8s local"
	case "last-command":
		return "<1s · exit 0"
	case "remote-identity":
		return "deploy@server"
	case "ssh-link":
		return "192.0.2.1:54321 → 192.0.2.10:22"
	case "remote-terminal":
		return "TTY /dev/pts/3 · xterm-256color"
	case "spotify":
		return "Artist — Song"
	case "progress":
		return "❚❚ 1:24 ███░░░ 3:42 ⏮ ⏭"
	case "logged-users":
		return "2 " + m.tr("users") + " · alex, sam"
	case "media-activity":
		return m.tr("Mic") + " " + m.tr("Active") + " · " + m.tr("Camera") + " " + m.tr("Inactive")
	case "time":
		return "14:32:08"
	}
	return config.DisplayMenuItem(entry)
}

func (m *model) componentPreview(entry, part string) string {
	switch entry + "." + part {
	case "spotify.track":
		return "Artist — Song"
	case "spotify.album":
		return "Album: Example"
	case "progress.playback":
		return "❚❚ 1:24 ███░░░ 3:42"
	case "progress.skip":
		return "⏮ ⏭"
	case "git-branch.branch":
		return "main"
	case "git-branch.repository":
		return "shellux"
	case "git-sync.ahead":
		return "↑2"
	case "git-sync.behind":
		return "↓1"
	case "runtimes.go":
		return "Go 1.25"
	case "runtimes.node":
		return "Node 22"
	case "runtimes.python":
		return "Python 3.13"
	case "runtimes.java":
		return "Java 21"
	case "dev-context.docker":
		return "default"
	case "dev-context.kubernetes":
		return "local"
	case "last-command.duration":
		return "<1s"
	case "last-command.exit":
		return "exit 0"
	case "remote-identity.user":
		return "deploy"
	case "remote-identity.host":
		return "server"
	case "ssh-link.client":
		return "192.0.2.1:54321"
	case "ssh-link.server":
		return "192.0.2.10:22"
	case "remote-terminal.tty":
		return "/dev/pts/3"
	case "remote-terminal.term":
		return "xterm-256color"
	}
	switch part {
	case "bar":
		return "████░░░░"
	case "sparkline":
		return "▂▃▅▇▆▄▂▃"
	case "percent":
		if entry == "packet-loss" {
			return "8%"
		}
		if entry == "swap" {
			return "39%"
		}
		return "42%"
	case "one":
		return "1m 1.92"
	case "five":
		return "5m 1.48"
	case "fifteen":
		return "15m 1.20"
	case "cores":
		return "7 " + m.tr("cores")
	case "read":
		return "R 1.4 MB/s"
	case "write":
		return "W 0.8 MB/s"
	case "samples":
		return "1/12 " + m.tr("lost")
	case "count":
		return "2 " + m.tr("users")
	case "names":
		return "alex, sam"
	case "microphone":
		return m.tr("Mic") + " " + m.tr("Active")
	case "camera":
		return m.tr("Camera") + " " + m.tr("Inactive")
	case "top":
		return "code (24%)"
	case "pressure":
		return m.tr("Normal")
	case "remaining":
		if entry == "volume" {
			return "66.0 GB " + m.tr("free")
		}
		if entry == "swap" {
			return "3.1 GB " + m.tr("free")
		}
		return "~3h 20m"
	case "name":
		if entry == "gpu" {
			return "Apple M1"
		}
		return "Home Wi-Fi"
	case "interface":
		return "en0"
	case "ip":
		return "192.168.1.24"
	case "connection":
		return "Wi-Fi"
	case "timezone":
		return "Berlin"
	case "utc":
		return "UTC+02:00"
	case "upload":
		return "↑ 1.4 MB/s"
	case "download":
		return "↓ 8.2 MB/s"
	case "latency":
		return "18 ms"
	case "value":
		switch entry {
		case "cpu":
			return "1.92 " + m.tr("load")
		case "ram":
			return "6.8 GiB"
		case "swap":
			return "2.0 / 5.1 GB"
		case "volume":
			return "179 / 245 GB"
		case "battery":
			return "⚡"
		case "cores":
			return "8 " + m.tr("cores")
		case "date":
			if m.language() == locale.German {
				return "15.10.2026"
			}
			return "2026-10-15"
		case "network-status":
			return m.tr("Connected")
		}
	}
	return m.tr(config.PartLabel(entry, part))
}

func (m *model) dialogView(width, height int, styles uiStyles) string {
	accent, muted, focused := styles.accent, styles.muted, styles.focused
	d := m.modal
	lines := []string{line(styles.heading(m.tr(d.title), 0), width), line("", width)}
	available := height - 7
	switch d.kind {
	case "input":
		lines = append(lines, line(d.input.View(), width))
		description := m.tr("Enter: apply · Esc: back")
		if d.field == "theme" || d.field == "preset" {
			description = m.tr("Name: a–z, 0–9 and hyphens (1–32 characters).")
		}
		lines = append(lines, muted.Render(line(description, width)))
	case "confirm":
		no, yes := m.tr("Keep editing"), m.tr("Discard")
		if d.action != "cancel" {
			no = m.tr("Back")
			yes = m.tr("Confirm")
		}
		a, b := "[ "+no+" ]", "[ "+yes+" ]"
		if d.selected == 0 {
			a = focused.Render(a)
		} else {
			b = focused.Render(b)
		}
		lines = append(lines, line(a+"  "+b, width))
		if notice := m.confirmationNotice(d.action); notice != "" {
			lines = append(lines, muted.Render(line(notice, width)))
		}
	case "select":
		start, end := window(len(d.choices), d.selected, available)
		listWidth := width
		previewWidth := 0
		if d.field == "animation" && width >= 64 {
			listWidth = min(30, width-34)
			previewWidth = width - listWidth - 2
		}
		preview := m.animationPreviewLines(previewWidth, available)
		count := end - start
		if previewWidth > 0 {
			count = available
		}
		for offset := 0; offset < count; offset++ {
			text := ""
			if i := start + offset; i < end {
				option := d.choices[i]
				mark := "  "
				if (d.field == "animation" || d.field == "style" || d.field == "background") && i == d.applied {
					mark = "✓ "
				}
				text = "  " + mark + m.tr(option.label)
				if option.color != "" && option.color != "default" {
					text += " " + lipgloss.NewStyle().Foreground(lipgloss.Color(option.color)).Render("██")
				}
				if i == d.selected {
					text = "› " + strings.TrimPrefix(text, "  ")
					text = focused.Render(line(text, listWidth))
				}
			}
			text = line(text, listWidth)
			if previewWidth > 0 {
				text += "  " + line(preview[offset], previewWidth)
			}
			lines = append(lines, text)
		}
		if previewWidth == 0 && (start > 0 || end < len(d.choices)) {
			lines = append(lines, muted.Render(line(fmt.Sprintf(m.tr("%d–%d / %d · ↑/↓ to scroll"), start+1, end, len(d.choices)), width)))
		}
	}
	for len(lines) < height-4 {
		lines = append(lines, line("", width))
	}
	lines = append(lines, accent.Render(wrapped(m.tr(d.error), width, 2)))
	help := m.tr("Enter: apply · Esc: back · Ctrl+C: discard")
	if d.kind == "select" {
		help = m.tr("↑/↓: select · Enter: apply · Esc: back")
		if d.field == "animation" || d.field == "style" || d.field == "background" {
			help = m.tr("↑/↓: select · Enter: preview · Ctrl+S: save · Esc: back")
		}
	}
	if d.kind == "confirm" {
		help = m.tr("←/→ or Tab: select · Enter: confirm · Esc: back")
	}
	footer := m.tr("The file stays unchanged until you save.")
	if d.kind == "confirm" && !confirmationWaitsForSave(d.action) {
		footer = ""
	}
	lines = append(lines, muted.Render(line(help, width)), muted.Render(line(footer, width)))
	return strings.Join(lines, "\n")
}

func (m *model) confirmationNotice(action string) string {
	switch action {
	case "cancel":
		return ""
	case "doctor-repair", "uninstall":
		return m.tr("This action runs immediately after confirmation.")
	case "uninstall-shellux":
		return m.tr("No files are removed until you confirm the next warning.")
	case "uninstall-shellux-final":
		return m.tr("Removal starts immediately and cannot be undone.")
	default:
		return m.tr("This change is applied permanently only when you save.")
	}
}

func confirmationWaitsForSave(action string) bool {
	switch action {
	case "cancel", "doctor-repair", "uninstall", "uninstall-shellux", "uninstall-shellux-final":
		return false
	default:
		return true
	}
}

func (m *model) animationPreviewLines(width, height int) []string {
	if width <= 0 || height <= 0 || m.modal == nil || m.modal.field != "animation" {
		return nil
	}
	result := make([]string, height)
	if m.previewAnimation == nil {
		result[0] = m.tr("Preview available after download.")
		return result
	}
	frame := strings.Split(animation.Frame(m.previewAnimation, m.previewFrame), "\n")
	if _, ok := m.previewAnimation.(animation.Clock); ok {
		frame = strings.Split(render.Clock(time.Now()), "\n")
	}
	if len(frame) > height {
		frame = frame[(len(frame)-height)/2:]
	}
	top := max(0, (height-len(frame))/2)
	for i := 0; i < len(frame) && top+i < height; i++ {
		result[top+i] = ansi.Truncate(frame[i], width, "")
	}
	return result
}
