# Language servers and spelling

PAD gives code and prose the help of a modern editor: problems underlined as you type, hover, go to definition, completion and spell checking. Code help comes from **language servers** (programs that speak the Language Server Protocol); spelling is built in. Both work in real files and in scratches. Spec: [phase-4.md](phase-4.md); decisions D-73 to D-76 in [decisions.md](decisions.md).

## What PAD does with servers

- PAD **finds servers on your `PATH`** and **never installs or downloads one**. Install them yourself (table below).
- With no server installed PAD behaves exactly as without LSP; it shows a one-time hint per language (`No X language server (LSP: Show Servers)`).
- Servers start after the first frame is drawn, when a tab that needs one is shown, and stop 60 seconds after the last tab of that language closes, and on quit.
- A server is a helper: typing never waits for it. If it hangs, PAD carries on; if it crashes, PAD restarts it (up to 3 times in 5 minutes, then says so in the status line; "LSP: Restart Servers" tries again). Your text is never at risk.
- One server process per language and project. The **project root** is the nearest folder above the file that holds one of the language's marker files (`go.mod`, `pyproject.toml`, `package.json`, `Cargo.toml`, `.git`, ...), else the file's own folder.
- **Scratches** work too. PAD shows a scratch to the server through a private copy (a "mirror") in PAD's machine-local state folder, so each scratch is its own one-file project and unrelated scratches never mix. Answers that point into a mirror open the scratch. A scratch needs a language (its extension): "Scratch: Set Language…" sets it. A scratch that was never written to disk is not sent.

## Commands and keys

All of these are in the palette (Ctrl+P, then `>`) and the `≡` menu under **Language**.

| Command | Key | What it does |
|---|---|---|
| Code: Show Hover | Alt+K | Info for the symbol at the cursor in a box next to it. Up/Down/PgUp/PgDn scroll; any other key closes it; Esc only closes |
| Code: Go to Definition | F12 | Opens the target (several: a short list). Targets in a scratch open the scratch |
| Code: Go Back | Alt+- | Back to where the last jump started (the last 50 jumps are kept, in memory only) |
| Code: Go Forward | (palette only) | The reverse of Go Back |
| Code: Complete | Ctrl+Space | Opens the completion popup now. It also opens by itself after 2 typed letters or a trigger character such as `.`. Tab or Enter accepts, Up/Down move, Esc closes |
| Problems: Show | (palette only) | List of the problems in this tab; Alt+S shows all open tabs. Enter jumps |
| Problems: Next / Previous | F8 / Shift+F8 | Move to the next or previous problem and select it |
| LSP: Show Servers | (palette only) | One row per language: the command found, or "not found" with the install hint for this OS; whether it runs; the last error. Enter opens its log |
| LSP: Restart Servers | (palette only) | Stops all servers and starts them again as tabs need them; clears a "crashed" state |
| LSP: Toggle for This Tab | (palette only) | Turns language help off for this tab until it is reopened |
| Spelling: Suggestions… / Add to Dictionary / Ignore in This Session | (palette only) | See Spelling below |
| Settings: Open Settings File | (palette only) | Opens `settings.toml` |

Some terminals do not send some of these keys (for instance Ctrl+Space in VS Code's terminal); the palette always works. See [keybindings.md](keybindings.md) and the key check in [spikes/key-input.md](spikes/key-input.md). Windows and Linux terminals are untested.

Problems are drawn as an underline under the text (curly where the terminal can; red for errors, yellow for warnings, grey for information and hints). The status line shows the counts (`✖2 ⚠5`) and the message of the problem under the cursor.

## Supported languages

The table is built in; each server is found by its command name on `PATH` (the first candidate found wins). Install hints are what "LSP: Show Servers" prints for your OS. Java and C# are best effort: PAD runs the server but they have not been checked as carefully.

| Language | Files | Server command | macOS (Homebrew) | Windows | Linux |
|---|---|---|---|---|---|
| Go | `.go` | `gopls` | `brew install gopls` | `go install golang.org/x/tools/gopls@latest` | `go install golang.org/x/tools/gopls@latest` |
| Python | `.py` `.pyi` | `basedpyright-langserver --stdio`, else `pyright-langserver --stdio`, else `pylsp` | `brew install basedpyright` | `pip install basedpyright` (or `npm install -g pyright`) | `pip install basedpyright` (or `npm install -g pyright`) |
| TypeScript / JavaScript | `.ts` `.tsx` `.mts` `.cts` `.js` `.jsx` `.mjs` `.cjs` | `typescript-language-server --stdio` | `brew install typescript-language-server typescript` | `npm install -g typescript typescript-language-server` | `npm install -g typescript typescript-language-server` |
| HTML | `.html` `.htm` | `vscode-html-language-server --stdio` | `brew install vscode-langservers-extracted` | `npm install -g vscode-langservers-extracted` | `npm install -g vscode-langservers-extracted` |
| CSS | `.css` `.scss` `.less` | `vscode-css-language-server --stdio` | same package | same package | same package |
| JSON | `.json` `.jsonc` | `vscode-json-language-server --stdio` | same package | same package | same package |
| YAML | `.yaml` `.yml` | `yaml-language-server --stdio` | `brew install yaml-language-server` | `npm install -g yaml-language-server` | `npm install -g yaml-language-server` |
| Bash | `.sh` `.bash` | `bash-language-server start` | `brew install bash-language-server` | `npm install -g bash-language-server` | `npm install -g bash-language-server` |
| Markdown | `.md` `.markdown` | `marksman server` | `brew install marksman` | `winget install marksman` (or `scoop install marksman`) | `snap install marksman` (or download from github.com/artempyanykh/marksman) |
| C / C++ | `.c` `.h` `.cc` `.cpp` `.cxx` `.hh` `.hpp` `.hxx` | `clangd` | `brew install llvm` (clangd also ships with the Xcode command line tools) | `winget install LLVM.LLVM` (or `scoop install llvm`) | `apt install clangd` (or your package manager's llvm / clang-tools package) |
| Rust | `.rs` | `rust-analyzer` | `brew install rust-analyzer` | `rustup component add rust-analyzer` | `rustup component add rust-analyzer` |
| Lua | `.lua` | `lua-language-server` | `brew install lua-language-server` | `winget install LuaLS.lua-language-server` (or `scoop install lua-language-server`) | your package manager, or github.com/LuaLS |
| TOML | `.toml` | `taplo lsp stdio` | `brew install taplo` | `cargo install --locked taplo-cli` (or `scoop install taplo`) | `cargo install --locked taplo-cli` |
| Java | `.java` | `jdtls` (needs JDK 17 or newer; slow to start) | `brew install jdtls` | `scoop install jdtls` | your package manager |
| C# | `.cs` | `csharp-ls` | `dotnet tool install -g csharp-ls` | `dotnet tool install -g csharp-ls` | `dotnet tool install -g csharp-ls` |
| Harper (spelling and grammar) | prose | `harper-ls --stdio` | `brew install harper` | `cargo install harper-ls` (or `scoop install harper`) | `cargo install harper-ls` (or your package manager) |

Go and Python are the languages checked on every change (real `gopls` and `basedpyright` in CI); the others are checked by hand.

## Settings

Everything below goes in `settings.toml` in PAD's config folder: `~/Library/Application Support/pad/` on macOS, `%AppData%\pad\` on Windows, `$XDG_CONFIG_HOME/pad/` or `~/.config/pad/` on Linux. Run **Settings: Open Settings File** to open it; PAD creates it from a commented template if it does not exist. PAD reads the file and never writes it, so your comments stay. Changes apply when you save it in PAD or when the terminal regains focus. A mistake keeps the previous settings and shows `settings.toml line N: …` in the status line.

Use another server or arguments for a known language (a list: the program, then its arguments):

```toml
[lsp.python]
command = ["pyright-langserver", "--stdio"]
```

Pass options to a server, or set environment variables for it:

```toml
[lsp.go]
init_options = { staticcheck = true }
env = { GOFLAGS = "-mod=mod" }
```

Add a language PAD does not know (needs `command` and `extensions`; `root_markers` is optional):

```toml
[lsp.zig]
command = ["zls"]
extensions = [".zig"]
root_markers = ["build.zig", ".git"]
```

Move a file type to another server by listing its extensions there (extensions set in `settings.toml` win over the built-in ones):

```toml
[lsp.cpp]
extensions = [".cc", ".cpp", ".hpp"]
```

Turn one language off, or all of LSP:

```toml
[lsp.rust]
enabled = false

[lsp]
enabled = false
```

Turn the automatic completion popup off (Code: Complete still works):

```toml
[completion]
auto = false
```

**Per pool.** `[pool.<name>]` names a pool (`path = "~/work-pool"`; start it with `pad --pool work` or `PAD_POOL=work`) and may override any section for that pool only. A pool's values replace the global ones key by key:

```toml
[pool.work]
path = "~/work-pool"

[pool.work.lsp.python]
command = ["pyright-langserver", "--stdio"]

[pool.work.spell]
engine = "builtin"
```

## Spelling

Spell checking works with nothing installed. Misspelled words get a dim straight underline and appear in Problems (marked `abc`), but are not counted in the `✖ ⚠` totals.

- **Built in (default).** An embedded English (US) word list, checked off the UI goroutine a moment after you stop typing. Prose files (`.md`, `.txt`, `.rst`, no extension, scratches) are checked in full, skipping code blocks and spans, links, URLs, emails and paths. In code files, comments and strings are checked. camelCase and snake_case words are split; all-caps words, words with digits and words under 3 letters are skipped.
- **Harper.** If `harper-ls` is on your `PATH`, `engine = "auto"` uses it instead (spelling and grammar). Grammar and style findings show as information problems.
- **Settings:**

  ```toml
  [spell]
  engine = "auto"      # "auto", "builtin", "harper" or "off"
  check_code = true    # comments and strings in code files
  ```

  `engine = "harper"` uses only Harper (nothing is checked when it is missing). Harper is a server, so `[lsp] enabled = false` also turns it off and `auto` then uses the built-in checker.
- **Personal dictionary.** `dictionary.txt` sits next to `settings.toml`: one word per line, one list per machine, shared by every pool. You can edit it by hand; PAD re-reads it when the terminal regains focus.
- **Commands**, with the cursor on a misspelled word:
  - **Spelling: Suggestions…** lists replacements (Enter replaces the word as one undo step) and the two actions below.
  - **Spelling: Add to Dictionary** adds the word to `dictionary.txt`.
  - **Spelling: Ignore in This Session** hides it until PAD quits.

## Troubleshooting

**No completion, hover or problems for a file.**

1. Run **LSP: Show Servers**. A language with "not found" needs its server installed (see the table; open a new terminal if you just installed it so `PATH` is current), then run **LSP: Restart Servers**.
2. Check the file has the right extension. For a scratch use **Scratch: Set Language…**.
3. Check LSP is not off: `[lsp] enabled` and `[lsp.<language>] enabled` in `settings.toml`, and **LSP: Toggle for This Tab**.
4. If the server is listed as running or crashed, press Enter on its row to open its **log**. The log is `lsp/<language>.log` in the pool's machine-local state folder (rotated once at 1 MiB); it holds the server's stderr and messages.
5. Servers that need a project (gopls needs `go.mod`, basedpyright likes `pyproject.toml`) work best in a folder with one; Java's `jdtls` can take a minute to start.

**"crashed 3 times".** PAD stopped restarting it. Read the log, fix the cause, then **LSP: Restart Servers**.

**A key does nothing.** Your terminal may not send it; use the palette command. See [keybindings.md](keybindings.md).

**Spelling flags a word you use.** Add it with **Spelling: Add to Dictionary**.
