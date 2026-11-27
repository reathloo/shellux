# Shellux integration for Zsh.
# Source this file from .zshrc after installing the shellux binary.

if (( $+functions[shellux_prompt] == 0 || ${shellux_integration_version:-0} < 31 )); then
  typeset -g shellux_integration_version=31
  typeset -g shellux_enabled="${shellux_enabled:-1}"
  typeset -g shellux_render_header="${shellux_render_header:-1}"
  typeset -g shellux_clear_startup_scrollback="${shellux_clear_startup_scrollback:-1}"
  typeset -g shellux_preserve_content="${shellux_preserve_content:-0}"
  typeset -g shellux_output_mode="${shellux_output_mode:-0}"
  typeset -g shellux_command_paused="${shellux_command_paused:-0}"
  typeset -g shellux_watch_pid="${shellux_watch_pid:-}"
  typeset -g shellux_command_started=""
  typeset -g shellux_profile_dir=""
  typeset -g shellux_profile_active=""
  typeset -g shellux_runtime_mode=""
  typeset -g shellux_watch_before_command=0
  typeset -g shellux_hover_file="${shellux_hover_file:-}"
  typeset -g shellux_hover_column=0
  typeset -g shellux_hover_row=0

  shellux_set_title() {
    # OSC 0 names both the terminal window and its tab. Never emit it to pipes.
    [[ -t 1 ]] || return 0
    printf '\033]0;Shellux\007'
  }

  shellux_resolve_runtime_mode() {
    local next_mode
    next_mode=$(command "${SHELLUX_BIN:-shellux}" session resolve 2>/dev/null) || next_mode=full
    case "$next_mode" in
      full|compact|off) shellux_runtime_mode=$next_mode ;;
      *) shellux_runtime_mode=full ;; # Compatibility with an older binary.
    esac
  }

  shellux_start_watch() {
    [[ -t 1 ]] || return 0
    [[ -n "$shellux_runtime_mode" ]] || shellux_resolve_runtime_mode
    [[ "$shellux_runtime_mode" != off ]] || return 0
    if [[ -n "$shellux_watch_pid" ]] && kill -0 "$shellux_watch_pid" 2>/dev/null; then
      return 0
    fi
    if [[ -z "$shellux_hover_file" || ! -f "$shellux_hover_file" ]]; then
      shellux_hover_file=$(mktemp "${TMPDIR:-/tmp}/shellux-hover.XXXXXXXX") || shellux_hover_file=""
    fi
    if [[ -n "$shellux_hover_file" ]]; then
      printf '0 0\n' >| "$shellux_hover_file"
    fi
    SHELLUX_HOVER_FILE="$shellux_hover_file" command "${SHELLUX_BIN:-shellux}" --watch --in-place --parent-pid $$ </dev/null >/dev/tty 2>/dev/null &!
    shellux_watch_pid=$!
  }

  shellux_prompt() {
    local shellux_status=$?
    if [[ -n "$shellux_command_started" ]]; then
      export SHELLUX_LAST_COMMAND_STATUS="$shellux_status"
      export SHELLUX_LAST_COMMAND_SECONDS="$(( SECONDS - shellux_command_started ))"
      shellux_command_started=""
    fi
    (( shellux_enabled )) || return 0
    [[ -n "$shellux_runtime_mode" ]] || shellux_resolve_runtime_mode
    if [[ "$shellux_runtime_mode" == off ]]; then
      shellux_render_header=1
      if [[ -n "$shellux_watch_pid" || -n "$shellux_hover_file" ]]; then shellux_mouse_stop; fi
      shellux_stop_watch || return $?
      return 0
    fi
    if [[ -z "$shellux_profile_dir" ]]; then
      shellux_profile_dir=$PWD
      shellux_profile_active=$(command "${SHELLUX_BIN:-shellux}" profile resolve 2>/dev/null)
    elif [[ "$PWD" != "$shellux_profile_dir" ]]; then
      local shellux_previous_profile=$shellux_profile_active
      local shellux_next_profile
      shellux_profile_dir=$PWD
      shellux_next_profile=$(command "${SHELLUX_BIN:-shellux}" profile resolve 2>/dev/null)
      if [[ "$shellux_previous_profile" != "$shellux_next_profile" || "$shellux_next_profile" == focus ]]; then
        shellux_reload "$shellux_next_profile" || return $?
        shellux_command_paused=0
        return 0
      fi
      shellux_profile_active=$shellux_next_profile
    fi
    shellux_set_title
    if (( shellux_output_mode )); then
      # Normal output keeps the full viewport until an explicit reload.
      shellux_render_header=0
      shellux_command_paused=0
      shellux_watch_before_command=0
      return 0
    fi
    whence -p "${SHELLUX_BIN:-shellux}" >/dev/null 2>&1 || return 0
    if (( shellux_render_header )); then
      if (( shellux_clear_startup_scrollback )); then
        local shellux_help
        shellux_help=$(command "${SHELLUX_BIN:-shellux}" --help 2>&1)
        if [[ "$shellux_help" == *"clear-scrollback"* ]]; then
          command "${SHELLUX_BIN:-shellux}" --once --reserve-header --clear-scrollback || return $?
        else
          command "${SHELLUX_BIN:-shellux}" --once --reserve-header || return $?
        fi
      elif (( shellux_preserve_content )); then
        command "${SHELLUX_BIN:-shellux}" --once --reserve-header --preserve-content || return $?
      else
        command "${SHELLUX_BIN:-shellux}" --once --reserve-header || return $?
      fi
      shellux_render_header=0
      shellux_clear_startup_scrollback=0
    fi
    shellux_preserve_content=0
    if (( ! shellux_output_mode )); then
      shellux_start_watch
    fi
    shellux_command_paused=0
    shellux_watch_before_command=0
  }
  shellux_stop_watch() {
    if [[ -n "$shellux_watch_pid" ]] && kill -0 "$shellux_watch_pid" 2>/dev/null; then
      kill -TERM "$shellux_watch_pid" 2>/dev/null || true
      for _ in {1..100}; do
        if ! kill -0 "$shellux_watch_pid" 2>/dev/null; then
          break
        fi
        sleep 0.01
      done
      if kill -0 "$shellux_watch_pid" 2>/dev/null; then
        print -u2 'shellux: live renderer did not stop in time'
        return 1
      fi
    fi
    shellux_watch_pid=""
  }
  shellux_mouse_start() {
    [[ -t 1 ]] || return 0
    (( shellux_enabled && ! shellux_output_mode && ! shellux_command_paused )) || return 0
    [[ "$shellux_runtime_mode" != off ]] || return 0
    # Mouse reports go to ZLE only while the dashboard is visible at the prompt.
    if [[ -n "$shellux_hover_file" ]]; then
      printf '\033[?1003h\033[?1006h' >/dev/tty
    else
      printf '\033[?1000h\033[?1006h' >/dev/tty
    fi
  }
  shellux_mouse_stop() {
    [[ -t 1 ]] || return 0
    printf '\033[?1000l\033[?1003l\033[?1006l' >/dev/tty
    shellux_hover_column=0
    shellux_hover_row=0
    [[ -n "$shellux_hover_file" && -f "$shellux_hover_file" ]] && printf '0 0\n' >| "$shellux_hover_file"
    return 0
  }
  shellux_mouse_widget() {
    local packet='' character button column row index result
    local -a coordinates
    for (( index = 0; index < 32; index++ )); do
      read -t 0.1 -k 1 character || break
      packet+=$character
      [[ "$character" == M || "$character" == m ]] && break
    done
    if [[ "$packet" == *M ]]; then
      coordinates=("${(@s:;:)${packet%M}}")
      button=${coordinates[1]}
      column=${coordinates[2]}
      row=${coordinates[3]}
      if [[ ${#coordinates} == 3 && "$button" == <-> && "$column" == <-> && "$row" == <-> ]]; then
        if (( button & 32 )); then
          if [[ -n "$shellux_hover_file" && -f "$shellux_hover_file" ]]; then
            if (( row != 1 )); then
              column=0
              row=0
            fi
            if (( column != shellux_hover_column || row != shellux_hover_row )); then
              shellux_hover_column=$column
              shellux_hover_row=$row
              printf '%s %s\n' "$column" "$row" >| "$shellux_hover_file"
            fi
          fi
          return 0
        fi
        if (( button == 0 )); then
          result=$(command "${SHELLUX_BIN:-shellux}" mouse "$column" "$row" 2>&1) || zle -M "$result"
        fi
      fi
    fi
    zle redisplay
  }
  shellux_hover_cleanup() {
    [[ -n "$shellux_hover_file" ]] && rm -f -- "$shellux_hover_file"
    shellux_hover_file=""
    return 0
  }
  shellux_reload() {
    if (( ! shellux_enabled )); then
      print -u2 "shellux: header is off; run 'shellux on'"
      return 1
    fi
    shellux_resolve_runtime_mode
    shellux_stop_watch || return $?
    if [[ "$shellux_runtime_mode" == off ]]; then
      shellux_render_header=1
      shellux_output_mode=0
      shellux_command_paused=0
      printf '\033]111\007'
      return 0
    fi
    local shellux_next_profile="${1:-$(command "${SHELLUX_BIN:-shellux}" profile resolve 2>/dev/null)}"
    shellux_profile_active=$shellux_next_profile
    shellux_profile_dir=$PWD
    shellux_set_title
    # The renderer clears history only after it has drawn the new header.
    # Clearing it first makes some terminals retain one blank history line.
    shellux_render_header=1
    command "${SHELLUX_BIN:-shellux}" --once --reserve-header --clear-scrollback || return $?
    shellux_render_header=0
    shellux_clear_startup_scrollback=0
    shellux_preserve_content=0
    shellux_output_mode=0
    shellux_start_watch
  }
  shellux_off() {
    (( shellux_enabled )) || return 0
    shellux_stop_watch || return $?
    shellux_enabled=0
    shellux_render_header=0
    shellux_clear_startup_scrollback=0
    shellux_preserve_content=0
    shellux_output_mode=0
    shellux_command_paused=0
    shellux_watch_before_command=0
    shellux_hover_cleanup
    printf '\033[r\033[H\033[2J'
  }
  shellux_on() {
    [[ -n "$shellux_runtime_mode" ]] || shellux_resolve_runtime_mode
    if (( shellux_enabled )) && [[ "$shellux_runtime_mode" != off ]]; then return 0; fi
    if [[ "$shellux_runtime_mode" == off && -z "${SHELLUX_MODE:-}" ]]; then export SHELLUX_MODE=full; fi
    shellux_runtime_mode=""
    shellux_enabled=1
    shellux_reload && return 0
    local result=$?
    shellux_enabled=0
    return "$result"
  }
  shellux_show_output() {
    local watch_running=0
    if [[ -n "$shellux_watch_pid" ]] && kill -0 "$shellux_watch_pid" 2>/dev/null; then
      watch_running=1
    elif (( shellux_output_mode )); then
      watch_running=paused
    elif (( shellux_watch_before_command )); then
      watch_running=1
    fi
    if (( ! shellux_enabled )); then
      SHELLUX_DIAG_SHELL=zsh SHELLUX_DIAG_ENABLED=0 SHELLUX_DIAG_WATCH=0 command "${SHELLUX_BIN:-shellux}" "$@"
      return $?
    fi
    [[ -n "$shellux_runtime_mode" ]] || shellux_resolve_runtime_mode
    if [[ "$shellux_runtime_mode" == off ]]; then
      SHELLUX_DIAG_SHELL=zsh SHELLUX_DIAG_ENABLED=1 SHELLUX_DIAG_WATCH=0 command "${SHELLUX_BIN:-shellux}" "$@"
      return $?
    fi
    shellux_stop_watch || return $?
    # A terminal scroll region cannot preserve lines that scroll past its top
    # edge. Clear the fixed view before using normal terminal scrollback.
    printf '\033[r\033[H\033[2J'
    shellux_render_header=0
    shellux_preserve_content=0
    shellux_output_mode=1
    shellux_command_paused=1
    SHELLUX_DIAG_SHELL=zsh SHELLUX_DIAG_ENABLED=1 SHELLUX_DIAG_WATCH="$watch_running" command "${SHELLUX_BIN:-shellux}" "$@"
  }
  shellux_settings() {
    shellux_stop_watch || return $?
    shellux_render_header=0
    shellux_preserve_content=0
    shellux_output_mode=1
    shellux_command_paused=1
    local settings_result=0
    SHELLUX_DIAG_VERSION="$shellux_integration_version" command "${SHELLUX_BIN:-shellux}" "$@" || settings_result=$?
    case "$settings_result" in
      0)
        if (( shellux_enabled )); then shellux_reload; fi
        ;;
      1) return 0 ;; # Deliberate cancellation is a normal shell completion.
      3) return 0 ;; # Shellux was uninstalled; do not restart its renderer.
      *) return "$settings_result" ;;
    esac
  }
  shellux() {
    case "${1:-}" in
      "") shellux_reload ;;
      settings|spotify) shellux_settings "$@" ;;
      show|background)
        if (( $# == 1 )); then
          shellux_show_output "$@"
        else
          command "${SHELLUX_BIN:-shellux}" "$@" || return $?
          if (( shellux_enabled )); then shellux_reload; fi
        fi
        ;;
      menu)
        if (( $# == 1 )) || [[ "${2:-}" == list ]]; then
          shellux_show_output "$@"
        else
          command "${SHELLUX_BIN:-shellux}" "$@" || return $?
          if (( shellux_enabled )); then shellux_reload; fi
        fi
        ;;
      theme|style|animation)
        command "${SHELLUX_BIN:-shellux}" "$@" || return $?
        if (( shellux_enabled )); then shellux_reload; fi
        ;;
      help|themes|styles|animations|status|doctor|update)
        shellux_show_output "$@"
        ;;
      off)
        if (( $# != 1 )); then
          command "${SHELLUX_BIN:-shellux}" "$@"
          return $?
        fi
        shellux_off
        ;;
      on)
        if (( $# != 1 )); then
          command "${SHELLUX_BIN:-shellux}" "$@"
          return $?
        fi
        shellux_on
        ;;
      reload) shellux_reload ;;
      exit) exit ;;
      *) command "${SHELLUX_BIN:-shellux}" "$@" ;;
    esac
  }
  if (( $+functions[clear] == 0 )); then
    clear() {
      command clear "$@"
      shellux_render_header=0
      shellux_preserve_content=0
    }
  fi
  shellux_before_command() {
    if [[ "${1:-}" != shellux* && "${1:-}" != shx* && -z "$shellux_command_started" ]]; then
      shellux_command_started=$SECONDS
    fi
    [[ -t 1 ]] || return 0
    (( shellux_enabled )) || return 0
    (( shellux_command_paused )) && return 0
    [[ -n "$shellux_runtime_mode" ]] || shellux_resolve_runtime_mode
    [[ "$shellux_runtime_mode" != off ]] || return 0
    shellux_set_title
    shellux_watch_before_command=0
    if [[ -n "$shellux_watch_pid" ]] && kill -0 "$shellux_watch_pid" 2>/dev/null; then
      shellux_watch_before_command=1
    fi
    shellux_stop_watch || return $?
    shellux_output_mode=1
    # The stopped renderer removes its rows before releasing the terminal.
    # Keep command output visible until the user reloads the header.
    # DECSTBM homes the cursor; keep command output at the shell's current row.
    printf '\0337\033[r\0338'
    shellux_render_header=0
    shellux_preserve_content=0
    shellux_command_paused=1
  }
  shellux_handle_resize() {
    [[ -t 1 ]] || return 0
    (( shellux_enabled )) || return 0
    # Help output and foreground applications own the viewport while paused.
    (( shellux_output_mode || shellux_command_paused )) && return 0
    local previous_mode=$shellux_runtime_mode
    shellux_resolve_runtime_mode
    if [[ "$shellux_runtime_mode" == off ]]; then
      shellux_mouse_stop
      shellux_stop_watch || return $?
      shellux_render_header=1
      printf '\033]111\007'
      zle reset-prompt 2>/dev/null || true
      return 0
    fi
    if [[ "$previous_mode" == off ]]; then
      shellux_render_header=1
      shellux_preserve_content=1
      shellux_prompt
      zle reset-prompt 2>/dev/null || true
      return 0
    fi
    # Terminal.app may reflow its existing screen grid before sending WINCH.
    # Clear only the visible viewport, preserve the cursor, then ask the live
    # renderer to draw one fresh fixed header. Scrollback remains intact.
    printf '\0337\033[H\033[2J\0338'
    if [[ -n "$shellux_watch_pid" ]] && kill -0 "$shellux_watch_pid" 2>/dev/null; then
      kill -WINCH "$shellux_watch_pid" 2>/dev/null || true
    else
      shellux_render_header=1
    fi
    zle reset-prompt 2>/dev/null || true
  }
  autoload -Uz add-zsh-hook
  add-zsh-hook -d precmd shellux_prompt 2>/dev/null || true
  add-zsh-hook -d preexec shellux_mark_clear 2>/dev/null || true
  add-zsh-hook -d preexec shellux_before_command 2>/dev/null || true
  add-zsh-hook precmd shellux_prompt
  add-zsh-hook preexec shellux_before_command
  add-zsh-hook -d zshexit shellux_hover_cleanup 2>/dev/null || true
  add-zsh-hook zshexit shellux_hover_cleanup
  if [[ -o interactive ]]; then
    autoload -Uz add-zle-hook-widget
    add-zle-hook-widget -d line-init shellux_mouse_start 2>/dev/null || true
    add-zle-hook-widget -d line-finish shellux_mouse_stop 2>/dev/null || true
    add-zle-hook-widget line-init shellux_mouse_start || true
    add-zle-hook-widget line-finish shellux_mouse_stop || true
    zle -N shellux_mouse_widget
    bindkey -M emacs '\e[<' shellux_mouse_widget
    bindkey -M viins '\e[<' shellux_mouse_widget
    bindkey -M vicmd '\e[<' shellux_mouse_widget
  fi
  if (( $+functions[TRAPWINCH] == 0 )); then
    TRAPWINCH() { shellux_handle_resize }
  fi
fi

alias shx='shellux reload'
command "${SHELLUX_BIN:-shellux}" update --auto </dev/null >/dev/null 2>&1 &!
