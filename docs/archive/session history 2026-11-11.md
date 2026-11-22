# Chat Session Transcript 2026-11-11

## Question 1

i used this terminal based editor and like it - eugenioenko/ttt: TTT Editor (Terminal Text Tool): A real alternative to VS Code, Zed, and Sublime that runs in your terminal. A TUI that feels like GUI. Single binary, zero config.. close to vscode and pretty quick to load. i am always working in the terminal and this makes my workflow easy. although one thing that i miss is that in vscode i can have unsaved untitled docs for random notes and they are there even after closing the window (same with notepad). does not look like ttt does that. can u check? also, are there any other popular similar tools that i should consider?

## Answer 1

```markdown
You're not imagining it. One of the big differentiators between VS Code/Notepad and most terminal editors is their treatment of untitled scratch buffers.

From what I can tell, TTT currently has workspace/layout restore, tabs, and project management, but not VS Code-style persistent untitled documents that survive restarts as first-class scratch pads. The documentation highlights restoring workspace layouts and tabs, but not restoring arbitrary unsaved buffers.

Also, the fact that there are recent issues discussing unsaved-buffer state and save detection suggests TTT still thinks primarily in terms of files-backed buffers rather than "untitled notes" as a major workflow.

For your workflow ("I'm in the terminal all day and want random notes that stick around"), I'd rank the options like this:

1. TTT + dedicated scratch directory (probably the simplest)

Instead of untitled docs, create a scratch folder:

mkdir -p ~/notes/scratch


Then inside TTT:

~/notes/scratch/note-2026-11-11.md


Not as elegant as VS Code's untitled tabs, but close enough if you keep many disposable notes.

2. Helix (hx)

My first recommendation for a terminal-first engineer.

Pros:

Extremely fast startup
Great defaults
LSP built-in
Multi-cursor
Actively developed
Single binary mentality, similar to TTT

Cons:

More terminal-native than GUI-like
Doesn't really solve the persistent untitled-buffer problem either

If you liked TTT, there's a good chance you'd like Helix.

3. Neovim (LazyVim or AstroNvim)

Pros:

Infinite flexibility
Huge ecosystem
Every workflow imaginable exists

Cons:

Configuration rabbit hole
Higher cognitive load

I usually wouldn't recommend plain Neovim to somebody who specifically says they like TTT because it feels like VS Code. TTT's appeal is largely not having to build your editor.

4. Zed in the terminal

You mentioned liking Zed. If most of your work is local (not SSH-only), Zed is worth another look:

zed .


Recent versions start very quickly and have Vim mode if desired.

The catch is that it's still fundamentally a GUI app.

5. Emacs + daemon mode

This is actually the closest match to your "persistent scratch notes forever" desire.

Emacs has:

*scratch*
automatic session persistence
org-mode notes
daemon mode with instant opens

But it's basically adopting a lifestyle rather than an editor.

What I'd do in your shoes

Given your recent setup conversations:

You like winget/simple installs
You spend a lot of time in Windows Terminal
You don't want to spend days configuring things
You liked TTT because it feels like VS Code

I'd stick with TTT and add one tiny habit:

~/notes/inbox.md
~/notes/today.md
~/notes/scratch/


Open those directly from TTT and treat them as persistent scratchpads.

If TTT eventually adds VS Code-style untitled session restore, you can switch immediately, but today I don't see evidence that feature exists.

One other editor you may not have seen yet is Micro. It's older and less IDE-like than TTT, but it's very friendly for terminal users coming from traditional editors. If your priority is "just edit text in a terminal without Vim weirdness," it's still surprisingly pleasant.
```

## Question 2

good suggestion. although i am already using obsidian for my daily notes and knowledge, basically a PKM. if i have to create a named doc, i might as well use that. but would be so nice to be in the terminal. :(

## Answer 2

```markdown
Yeah, I think you've hit the exact gap.

You don't really want a notes app. You already have Obsidian for that. What you're missing is a terminal scratchpad:

open terminal
hit a key
jot random thoughts
close everything
come back tomorrow
the random junk is still there

VS Code's untitled buffers are surprisingly hard to replace because most terminal editors come from a Unix mindset where "a buffer should eventually correspond to a file."

A few ideas that might actually fit your workflow:

Option 1: Use a dedicated "scratch" file in Obsidian's vault

Since you're already committed to Obsidian, add:

Obsidian/
└── Scratch/
    └── terminal-scratch.md


Then:

ttt ~/Obsidian/Scratch/terminal-scratch.md


Leave it permanently open in TTT.

Not as nice as untitled buffers, but you get:

terminal workflow
Obsidian indexing
sync/backup
no new system to maintain
Option 2: Use a terminal note tool instead of a full editor

Some people keep a file like:

~/.scratch.md


and bind a shell alias:

alias note='ttt ~/.scratch.md'


Then:

note


becomes your equivalent of launching a VS Code untitled tab.

Option 3: Look at Helix's scratch mode

Helix supports opening a new buffer without a file:

hx


The catch is that, once you quit, it's gone unless saved.

So it solves "quick note" but not "persistent note."

Option 4: Neovim + persistence plugins

This is actually where Neovim starts to shine.

Plugins like:

folke/persistence.nvim
rmagatti/auto-session

can restore entire editing sessions, including unnamed buffers in some configurations.

The downside is obvious: now you're maintaining Neovim.

Option 5: A tiny hack I might actually recommend

Create:

~/Obsidian/Scratch/$(hostname)-terminal.md


Then alias:

alias scratch='ttt ~/Obsidian/Scratch/terminal.md'


Treat it like a whiteboard.

Every few days:

move useful notes into Obsidian proper
delete the rest

This mimics how I see many engineers use VS Code untitled buffers anyway. Those tabs often become semi-permanent scratchpads rather than truly temporary documents.

Honestly, if I were designing your ideal tool, it would be:

TTT UI
built-in terminal
automatic persistence of unnamed buffers to something like:
~/.local/share/ttt/scratch/

automatic restore on startup

That feature feels completely aligned with the "VS Code in a terminal" pitch of TTT Editor. The project already supports workspaces and layout restoration, but I haven't found evidence of VS Code-style persistent untitled notes.

One thought: because TTT Editor is moving fast and already has a fairly active issue tracker, this might be a genuinely good feature request. I suspect lots of terminal-first developers would want exactly what you're describing.
```

## Question 3

wondering how much of an effort it is to build something myself using github copilot? 🤔
simple editor sounds easy, but lsp and syntax higlighting gets us into "lot of work" territory i guess.

## Answer 3

```markdown
Honestly? Less work than you might think.

The hard part isn't building an editor anymore. The hard part is resisting the urge to keep adding features.

For your specific use case, I'd build it.

What you're actually trying to create

Not another VS Code.

More like:

ttt-lite:
✓ terminal UI
✓ multiple tabs
✓ persistent unnamed buffers
✓ fuzzy file open
✓ syntax highlighting
✓ fast startup
✗ extensions
✗ debugger
✗ git UI
✗ settings jungle


That's a very achievable scope.

The good news: syntax highlighting is basically solved

You don't implement syntax highlighting yourself anymore.

For example, in Go:

charmbracelet/bubbletea → TUI framework
charmbracelet/lipgloss → styling
alecthomas/chroma → syntax highlighting

Or in Rust:

ratatui
syntect

You're talking days, not months.

LSP is also less scary than it used to be

The trick is:

don't write an LSP server.

Just become an LSP client.

Many editors do essentially:

Editor
   |
   v
typescript-language-server

gopls

pyright

rust-analyzer


The language server does all the smart stuff.

You send JSON-RPC messages.

You receive:

completions
diagnostics
hover
go-to-definition

Again, lots of plumbing, but not PhD-level work.

Here's how I'd phase it
Phase 1 (weekend project)

Scratch buffers + persistence.

Features:

open/edit text
multiple tabs
autosave session
restore on startup

Store buffers:

~/.local/share/myeditor/

session.json
buffer1.txt
buffer2.txt


This alone solves your actual problem.

Maybe 1-2 evenings with Copilot.

Phase 2

File explorer.

Something like:

Ctrl-P


opens fuzzy finder.

Use:

sahilm/fuzzy

or

junegunn/fzf

libraries.

Another evening.

Phase 3

Syntax highlighting.

Drop in Chroma or Syntect.

Probably half a day.

Phase 4

LSP.

This is where project complexity roughly doubles.

You suddenly need:

opened document tracking
incremental updates
diagnostics
async communication

Still very doable, but now you're building an editor rather than a scratchpad.

What I'd actually do

I wouldn't start from zero.

I'd fork something.

Some candidates:

micro

Written in Go.

Single binary.

Very hackable.

Has plugin system.

A lot less code than Neovim.

ttt

If you already like it, this is actually interesting.

Add:

Persistent Scratch Buffers


and send a PR.

Might be 500-1000 lines instead of maintaining your own editor forever.

Helix

Probably too large for a casual fork.

Fantastic editor, but not where I'd start if the goal is personal customization.

The hidden cost

Not building it.

Maintaining it.

The first version:

"this is awesome"

Two weeks later:

"would be nice if Ctrl+Backspace worked"

Then:

"git diff pane"

Then:

"terminal split"

Then:

"find references"

Then:

"tree view"

Then:

"well, I've accidentally recreated a bad version of VS Code."

That's the actual trap.

My gut feeling for you

Given your recent experiments with Intelligent Terminal, GitHub CLI tools, custom terminal setup, and the fact that you're already comfortable with Go-installed utilities in ~/.local/bin, I'd build a very opinionated scratch-first editor, not a general editor.

Something like:

terminal-scratch

Ctrl-N  -> new scratch buffer
Ctrl-P  -> open file
Ctrl-S  -> save scratch as file
Ctrl-Q  -> quit

Everything autosaved.
Everything restored.
Starts in 50 ms.


No LSP initially.

No language intelligence.

Just solve the one thing that annoys you about TTT Editor.

My estimate: with GitHub Copilot doing most of the coding, a working MVP in Go using Bubble Tea could be hacked together over a weekend. Getting to "better than TTT" would take months.
```

## Question 4

just for fun brainstorming, can you list down all features of vscode and ttt side-by-side along with what u recommend i should build for a new expeerimental tool? i want to have that visual to decide what i should and what i should not add to the list before starting.

## Answer 4

```markdown
This is actually a great exercise because it forces you to define what problem you're solving.

The mistake most editor projects make is:

"Let's build a terminal editor."

The successful ones start with:

"What's the smallest editor I'd be excited to use every day?"

Given how you work (terminal-first, already have Obsidian, want something lightweight, care about startup speed), I'd optimize for context switching and scratch-work, not for becoming another IDE.

Feature Matrix
Feature	VS Code	TTT	Should Your Tool Have It?	Why
Open files	✅	✅	✅	Mandatory
Multiple tabs	✅	✅	✅	Mandatory
Split panes	✅	✅	✅	Extremely useful
File explorer	✅	✅	✅	Basic navigation
Fuzzy file open (Ctrl+P)	✅	✅	✅	Huge ROI
Search in project	✅	✅	✅	Must-have
Replace in project	✅	✅	✅	Must-have
Syntax highlighting	✅	✅	✅	Easy with existing libs
Session restore	✅	✅	✅	Core feature
Persistent untitled buffers	✅	❓ / Limited	⭐ YES	Your primary differentiator
Autosave scratch notes	❌	❌	⭐ YES	Killer feature
Recent files	✅	✅	✅	Easy win
Vim bindings	Extension	✅	Maybe	Nice but not MVP
Mouse support	✅	✅	Maybe	Depends on framework
Minimap	✅	✅	No	Visual clutter
Git integration	✅	Basic	No	Use CLI
Merge editor	✅	No	No	
Extensions	✅	No	Absolutely not	
Marketplace	✅	No	Definitely not	
Themes	✅	✅	Maybe later	
Remote SSH	✅	No	No	
Debugger	✅	No	No	
Notebooks	✅	No	Hell no 🙂	
AI Chat	✅	No	No	
Terminal	✅	✅	Maybe	
LSP	✅	Limited	Later	
Refactoring	✅	LSP-based	Later	
Code actions	✅	LSP-based	Later	
Diagnostics	✅	Some	Later	
What VS Code Actually Gets Right

Most people think:

VS Code succeeds because of LSP.

I don't think that's true.

Its real strengths are:

1. Persistence

You can do stupid things.

Open:

Untitled-1
Untitled-2
random.py
temp.txt

Close VS Code.

Reboot.

Everything comes back.

That sounds tiny until you've used it for years.

2. Universal Launchpad

VS Code became:

editor
notes app
markdown viewer
git tool
terminal
SQL client
JSON editor

People live inside it.

3. Good Defaults

No setup required.

What Terminal Editors Usually Miss

Terminal editors optimize for:

Edit file
Save file
Exit


while many developers actually do:

Think
Write idea
Run command
Open file
Take note
Paste output
Close laptop
Resume tomorrow


That workflow generates lots of "temporary" text that's not temporary.

What I'd Build

Instead of:

VS Code in terminal


I'd build:

Thinking Environment


for developers.

The Core Concept

Everything is a buffer.

Buffers can be:

file
scratch
shell output
clipboard history
AI conversation
todo list


all treated identically.

Example Session

You launch:

x


Startup:

──────────────────────────
scratch-1
scratch-2
today.md
bug-notes
──────────────────────────


Everything restored automatically.

Startup time:

< 100 ms

Feature I Would Steal From Obsidian

Daily scratch.

Every day:

2026-11-11


gets created automatically.

Think journal meets IDE.

Feature I Would Steal From tmux

Panes are persistent.

Not the shell process.

The layout.

When you return:

same tabs
same splits
same scratchpads


are still there.

Feature I Would Steal From Browsers

Suspended tabs.

Imagine:

200 open buffers


without consuming memory.

Everything serialized to disk.

Feature I Would Steal From Claude Code / Copilot

Transcript buffers.

Example:

Ctrl+Shift+A


opens:

AI Buffer


Responses become searchable notes.

Not a chat window.

An editable document.

The "Hell Yes" Features

If I were making a roadmap, these are the ones I'd circle.

MVP

✅ Open/edit files

✅ Tabs

✅ Split panes

✅ Session restore

✅ Persistent untitled buffers

✅ Autosave

✅ Ctrl+P fuzzy open

✅ Search

✅ Syntax highlighting

Version 2

✅ Embedded terminal

✅ Project-wide search

✅ LSP support

✅ Diagnostics

✅ Code completion

Version 3

✅ AI buffer

✅ Clipboard history

✅ Command output buffers

✅ Workspaces

The "Never Build These" List

These are giant traps:

❌ Extension marketplace

❌ Theme marketplace

❌ Debugger

❌ Source control UI

❌ Collaboration

❌ Notebook support

❌ Remote development

❌ Settings explosion

❌ Custom scripting language

Every editor that starts adding these eventually becomes a slow clone of VS Code.

My Wild Guess

If you actually ended up building something for fun, I'd bet the thing that would make it interesting isn't LSP at all.

It's this one feature:

Everything is auto-saved.
Nothing is ever lost.
No filename required.


VS Code accidentally made developers rely on persistent untitled buffers, but hardly any terminal editor has copied the experience well.

If you built a terminal-first editor whose slogan was:

"Like VS Code's untitled tabs, but that's the whole philosophy."

I'd immediately understand why it exists. And honestly, I'd probably try it.
```

## Question 5

love that. please draft that to a doc.
next i want to discuss some ideas on tools/technologies/platforms to build this on - need to work on windows/linux/mac alike.

## Answer 5

```markdown
Project Draft: Scratch-First Terminal Editor
Working Title

Project X (placeholder)

Tagline:

Like VS Code's untitled tabs, but that's the whole philosophy.

Alternative taglines:

A thinking environment for developers.
Terminal-native. Scratch-first. Never lose a thought.
Everything is a buffer.
The editor for ideas before they become files.
The Problem

Modern developers spend much of their day in a terminal.

While tools like VS Code provide excellent persistence for untitled documents, most terminal editors still follow a file-centric workflow:

Open file
Edit file
Save file
Close file


In reality, much of a developer's work revolves around temporary information:

debugging notes
SQL snippets
shell commands
meeting notes
architecture ideas
AI-generated content
copied logs
draft code

These "temporary" notes often become surprisingly important.

VS Code's persistent untitled tabs accidentally solve this problem well.

Most terminal editors do not.

Vision

Instead of building another editor, build a thinking environment for developers.

The primary goal is not code editing.

The primary goal is reducing friction between:

Thinking
Writing
Exploring
Building


Every interaction should feel lightweight, immediate, and safe.

Nothing gets lost.

Nothing requires naming up front.

Everything can become a file later.

Design Principles
1. Everything Is a Buffer

A buffer may represent:

a file
a scratch document
terminal output
clipboard history
AI conversation
meeting notes
TODO list

The user should not feel an artificial distinction.

All information is editable.

All information is searchable.

All information is persistent.

2. Filenames Are Optional

Traditional editors assume:

Create file
Then write


This editor assumes:

Write
Then decide later if it deserves a file


Scratch buffers should be first-class citizens.

3. Autosave Everything

There is no save anxiety.

Every change is written automatically.

No manual save operation should ever be required for persistence.

4. Restore Everything

After restart:

tabs return
panes return
cursor locations return
scratch buffers return
search history returns

The user should feel like the editor never truly closes.

5. Fast Startup

Target:

<100 ms


Goal:

Startup should feel closer to launching a terminal application than launching an IDE.

Differentiation
What VS Code Does Well

✅ Persistent untitled documents

✅ Strong session restore

✅ Excellent defaults

✅ Flexible workspace

What Terminal Editors Do Well

✅ Fast startup

✅ Lightweight

✅ Terminal-native workflows

✅ SSH friendliness

✅ Low resource usage

Proposed Positioning

Take:

VS Code's persistence
terminal editor responsiveness
Obsidian-like note capture

Combine them into a single workflow.

Core User Experience
Developer starts day
x


Editor opens instantly.

Workspace appears exactly as it was left.

scratch-1
bug-notes
today
api-ideas
main.go


All tabs restored.

No loading workflow.

No recovery dialog.

Developer captures idea
Ctrl+N


Creates:

Scratch #31


No filename required.

Immediately editable.

Automatically persisted.

Developer later decides it matters
Ctrl+Shift+S


Save scratch buffer as:

architecture-notes.md


Scratch becomes a normal file.

Feature Matrix
MVP
Editing
text editing
tabs
split panes
undo / redo
multi-buffer support
Navigation
fuzzy file finder
recent files
workspace switcher
Search
search current buffer
project search
replace
Persistence
session restore
autosaved scratch buffers
persistent untitled documents
layout restoration
Display
syntax highlighting
themes (minimal set)
Version 2
Developer Features
embedded terminal
file explorer
LSP support
diagnostics
autocomplete
hover information
go-to-definition
code actions
Version 3
Knowledge Features
AI Buffers

AI results become editable documents.

Not a chat pane.

Not a modal popup.

Actual editable content.

Example:

Ctrl+Shift+A


Creates:

AI Scratch Buffer


Responses can be edited, reorganized, and saved.

Clipboard History Buffers

Create searchable clipboard timeline:

clipboard-1
clipboard-2
clipboard-3

Command Output Buffers

Instead of:

git diff


scrolling away forever:

Output Buffer: git diff


becomes persistent and searchable.

Daily Notes Concept

Inspired by Obsidian.

Each day automatically creates:

2026-11-11.md


or

Daily Buffer: 2026-11-11


No setup required.

Serves as:

scratch space
work journal
meeting notes
command log
Workspace Philosophy

Workspace should behave like tmux.

Not in terms of terminal emulation.

In terms of persistence.

Users should be able to reopen weeks later and find:

same tabs
same panes
same position
same notes
Features Explicitly Out of Scope

These create disproportionate complexity.

Never Build
extension marketplace
theme marketplace
debugger
notebook support
live collaboration
source control UI
remote development platform
plugin ecosystem
custom scripting language
settings explosion

Use existing tools for these concerns.

Architecture Goal

The editor should remain:

Small
Fast
Predictable
Hackable
Portable


Ideal distribution model:

Single binary
Zero config
Cross platform


Supported platforms:

Windows
Linux
macOS
Success Metric

A developer should be able to think:

"I need somewhere to put this quickly."

and instinctively launch this editor instead of:

VS Code
Notepad
Obsidian
a browser tab
a temporary text file

because the friction approaches zero.

Guiding Principle

Every thought deserves a place to land, but not every thought deserves a filename.

Next discussion: technology choices

For our next pass, I'd compare these stacks specifically:

Stack	Why InterestingGo + Bubble Tea + Lip Gloss + Chroma	My current favorite. Single static binaries, excellent Windows support, great TUI ecosystem, easy distribution.
Rust + Ratatui + Syntect	Highest performance, strongest type system, closest to Helix/Zed engineering quality, but larger learning curve.
Tauri + Web UI	Lets you build a VS Code-like experience quickly but sacrifices the "true terminal app" identity.
Fork TTT	Lowest effort path if scratch buffers are the main differentiator.
Fork Micro	Easier codebase than TTT, proven editor foundation.
Fork Helix	Powerful but much larger and more opinionated architecture.

My gut says your strongest option is Go + Bubble Tea or forking TTT itself. Those are the only routes that feel likely to produce a working cross-platform prototype in weeks rather than months.
```

## Question 6

that helps. ty!
can we also spitball some names - fun, short, maybe acronym

## Answer 6

```markdown

This is the fun part 😄

I'd optimize for:

1-2 syllables
easy to type
easy to winget install
easy GitHub repo name
not obviously "yet another editor"
ideally hints at scratch, thinking, buffers, or capturing ideas
My Favorites
jot
jot


Pros:

tiny
memorable
exactly what the tool does

Tagline:

Jot. Think first. Name later.

ink
ink


Tagline:

Everything starts as ink.

or

Permanent enough to keep. Temporary enough to think.

draft
draft


Tagline:

Every file starts as a draft.

seed
seed


Because ideas become files.

thought
  ↓
seed
  ↓
document

stash
stash


Developer-friendly.

stash


feels natural.

spark
spark


For ideas.

Might already be overloaded in tech though.

memo
memo


Old-school.

Clean.

nook
nook


A small place where thoughts live.

reef
reef


A place where lots of little things accumulate.

dock
dock


Ideas come in and stay until ready.

Acronym Ideas
TAB

Thinking And Buffers

Simple.

tab


though command collisions may be annoying.

PAD

Persistent Autosaved Documents

or

Personal All-purpose Drafts

pad


I actually like this a lot.

TIL

Terminal Idea Lab

Also has the "Today I Learned" meaning.

til


Pretty neat.

NAP

Notes And Pads

Because notes can "sleep" and come back.

SCR

Scratch Collection Repository

Feels too technical though.

BUF

Buffer Until File

😂

Very on-brand.

Terminal-Flavored Names
scratch

Obvious.

scratch


Maybe too generic.

buffer
buffer


Almost too honest.

stashd

Like a daemon for thoughts.

sidecar

My favorite "developer" name.

A sidecar carries extra stuff.

Your editor carries:

notes
snippets
logs
thoughts

alongside your work.

overflow

Where thoughts go before they belong somewhere else.

cockpit

A central place to operate from.

workbench

Probably too long but conceptually strong.

Names Inspired by Obsidian
ember

A thought before it becomes a fire.

kindle

As in "kindling ideas".

Unfortunately Amazon owns this space.

flint

Creates sparks.

Strong terminal-developer vibe.

slate

Like an always-available writing surface.

I really like:

slate

The "Everything is a Buffer" Names
buf
buf


Tiny.

Memorable.

Geeky.

buoy

Pronounced "boo-ee".

Thoughts floating around until needed.

drift

Because ideas drift in and out.

pool

A pool of ideas and buffers.

If It Were My Project

My top 10 shortlist would be:

Name	WhySlate	Clean, memorable, writing-oriented
Jot	Instantly understood
Ink	Short and elegant
Pad	Perfect for scratch-first editor
TIL	Fun acronym and developer meaning
Seed	Ideas become files
Sidecar	Great developer branding
Flint	Strong terminal vibe
Stash	Natural workflow metaphor
Buf	Extremely nerdy and memorable

And if I were betting on what could actually become a recognizable open-source project, my favorites are:

Slate
Jot
Pad
Ink
Sidecar


Of those, Pad feels the most aligned with your vision:

Persistent Autosaved Documents

It sounds simple, almost boring.

Which is exactly what successful developer tools often are. You don't launch an IDE. You launch:

pad


...and start thinking.
```
