package config

// Template is the commented settings file written by "Settings: Open Settings
// File" when none exists. Every setting appears with its default; the active
// lines parse to exactly Defaults() (a test checks it).
const Template = `# PAD settings. PAD reads this file and never rewrites it, so your comments
# and layout stay as they are. Changes apply when you save it in PAD or when
# the terminal window regains focus. A mistake keeps the previous settings and
# is shown in the status line.
#
# Settings PAD changes itself (tab position, mouse, autosave for files) are not
# here; they live in the pool's local state.

# Language servers (code help: problems, hover, go to definition, completion).
[lsp]
enabled = true

# One table per language. A language PAD already knows only needs the keys you
# want to change; a new language needs command and extensions.
#
# [lsp.python]
# enabled = true
# command = ["basedpyright-langserver", "--stdio"]   # program and arguments
# extensions = [".py"]
# root_markers = ["pyproject.toml", ".git"]
# init_options = {}                                  # passed to the server as is
# env = {}                                           # extra environment variables

# Spell checking. engine: "auto" (Harper if installed, else the built-in
# checker), "builtin", "harper" or "off". check_code covers comments and
# strings in code.
[spell]
engine = "auto"
check_code = true

# Completion popup. auto = false opens it only on request.
[completion]
auto = true

# Named pools: "pad --pool work" (or PAD_POOL=work) opens the pool at path.
# A pool may override any section above; its values replace the global ones
# key by key.
#
# [pool.work]
# path = "~/work-pool"
#
# [pool.work.spell]
# engine = "builtin"
#
# [pool.work.lsp.python]
# command = ["pyright-langserver", "--stdio"]
`
