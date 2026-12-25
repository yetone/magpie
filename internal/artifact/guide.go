package artifact

import (
	"fmt"
	"slices"
	"strings"
)

// The guide is how a page calls each capability, written for the agent
// that writes the page: what claude.use(name) resolves to on magpie, the
// calls' shapes and what they answer, and what differs from claude.ai.
// It follows runtime.js, db.go and caps.go here; a change to what a page
// can call changes it too (TestGuideNamesWhatRuntimeServes).

// guideIntro goes first, whatever is asked.
const guideIntro = `How a Magpie Artifact page calls its capabilities (runtime contract 0.2.110).

Declare each one the page uses in publish_artifact's capabilities, then in the page:
  const db = await claude.use("db")   // the capability's calls, or null
null means this view can't run it (not declared, a shared copy, or a capability magpie doesn't serve): render the page without it and light the feature up when the promise resolves. window.claude has use() (and non-enumerable claude.hot for hot-reload snapshot/ready/accept handoff across version updates); the namespace is frozen, so keep the reference and wrap it, never assign to it. The viewer mirrors its light/dark theme onto document.documentElement.dataset.theme. A call that fails rejects with an Error that has .code (below) and .message.

Who views it: a page opens on this computer, from magpie, and its viewer is its owner; db, assets and sample keep their data in magpie here. A link the user shares on usemagpie.ai shows a copy of the page to anyone with it. There db, user and room work for its visitors: they sign in on the link's page (level "interact", guest: true), and one not signed in only views (level "view", not in the room). Every other capability but permissions resolves null there, so a page that may be shared works without them (show the data the version embeds, or say it is read-only).

Values from db, a model's answer or a file are never markup: set them with textContent, or escape & < > " ' before they join HTML.

Offline bundled libraries (served from magpie, no internet required): /a/_libs/react.js (React 18), /a/_libs/react-dom.js (ReactDOM 18), /a/_libs/jsx.js (Sucrase JSX/TSX/TypeScript compiler + auto-runner for <script type="text/tsx|text/jsx|text/babel"> + LucideReact proxy), /a/_libs/tailwind.js (Twind Tailwind v3 live utility CSS), /a/_libs/lucide.js (Lucide icons), /a/_libs/recharts.js (Recharts 2.15 + PropTypes), /a/_libs/papaparse.js (PapaParse CSV), /a/_libs/lodash.js (Lodash 4.17), /a/_libs/d3.js (D3 v7), /a/_libs/three-188.js (Three.js r188), /a/_libs/katex.js + /a/_libs/katex.css (KaTeX math), /a/_libs/chart.js (Chart.js 4.5), /a/_libs/grid.js + /a/_libs/grid.css (Grid.js 5), /a/_libs/mermaid.js (Mermaid 11), /a/_libs/pele.js (Pele 1.13; also draws Mermaid text: pele.render(text).svg), /a/_libs/marked.js (Marked 15; raw HTML comes out as text), /a/_libs/fonts.css (Inter/DM Sans/Space Grotesk), plus /a/_libs/importmap-three-188.json (an import map with every library), /a/_libs/esm-*.mjs (standard ES module shims), and /a/_libs/manifest.json. Supporting .jsx/.tsx/.ts files are transparently compiled to JS on serve, and publish_artifact accepts standalone .jsx/.tsx file_path components directly.
Three.js: r188 differs from r170 in that MultiplyBlending and SubtractiveBlending need premultipliedAlpha: true on the material, and a LightProbe lights nothing (use a HemisphereLight or scene.environment). A page made with r170 has it at /a/_libs/three.js and /a/_libs/esm-three.mjs, and keeps it until you change that address to three-188.js or esm-three-188.mjs; a .jsx/.tsx component does when it has the comment // /a/_libs/three-188.js.
`

var guideCaps = []struct{ name, text string }{
	{"db", `db: data kept outside the page, which the page reads and writes and you read and seed with artifact_data.
Declare {"db": {}} or {"db": {"rules": [{"path": "votes", "read": "view", "write": "owner"}]}}. read and write are levels, least to most: "view", "interact", "admin", "owner"; "self" is a level nobody holds, for a {self} rule's prefix ({"path": "votes", "read": "view", "write": "self"}, {"path": "votes/{self}", "read": "view", "write": "interact"}). Opened on the user's computer, a page's viewer is the owner, so rules decide nothing; on a shared link they decide what its visitors read and write, so write them for that.
Paths: segments joined by "/"; an odd count is a collection ("votes"), an even one a document ("votes/v1"). data/users/<id>/... is the viewer's own (id from user.id()).
  const ref = db.doc("polls/p1")          // or db.collection("polls").doc("p1"); .doc() with no id makes one
  const snap = await ref.get()            // snap.exists, snap.id, snap.data(): the object, or undefined
  await ref.set({title: "Lunch"})          // the whole document; a JSON object
  await ref.update({title: "Dinner"})      // merges into it; fails invalid_argument when it doesn't exist
  await ref.delete()
  const added = await db.collection("votes").add({choice: "a"})   // a ref with a new id
  const q = db.collection("votes").where("choice", "==", "a").orderBy("at", "desc").limit(50)
  const qs = await q.get()                // qs.docs (each like snap), qs.size, qs.empty, qs.docChanges(); q.startAfter(lastSnap), await q.count()
  const batch = db.writeBatch(); batch.set(ref, {n: db.FieldValue.increment(1), ts: db.FieldValue.serverTimestamp()}); await batch.commit()
  await db.runTransaction(async (tx) => { const s = await tx.get(ref); tx.update(ref, {tags: db.FieldValue.arrayUnion("ok")}); })
  const off = q.onSnapshot((qs) => render(qs.docs.map((d) => ({id: d.id, ...d.data()}))), (err) => show(err))
  off()                                   // stop listening
  ref.onSnapshot((snap) => ..., (err) => ...)   // one document, the same way
where's ops: == != < <= > >= in not-in array-contains (in and not-in take an array). orderBy(field, "asc" | "desc").
onSnapshot calls back at once with what is there, then whenever another view or artifact_data changes it; this page's own writes show at once with snap.metadata.hasPendingWrites true. Offline writes (when offline or passed {offlineQueue: true}) queue in IndexedDB and replay automatically on reconnect (db.pendingCount(), await db.flush()). Subscribe once per query, outside render. An empty db is normal: seed what the page needs with artifact_data after publishing, never data hard-coded in the page.
Codes: invalid_argument, quota_exceeded, transform_error (data that isn't JSON), unavailable, revoked (the artifact was deleted).`},
	{"user", `user: who views the page.
Declare {"user": {}} for the viewer's id: without it id() and me().id are null and profiles() is {}. isOwner(), canEdit() and can(name) need no declaration.
  const user = await claude.use("user")
  await user.id()        // an opaque id, stable for this viewer; store it, never a name
  await user.me()        // {id, name, avatarUrl, color, email, isOwner, canEdit}
  await user.isOwner()   // true here
  await user.canEdit()   // true here
  await user.can("data.write")   // also "files.write", "assets.write", "people.add" (true for local owner)
  await user.profiles([id1, id2], {roles: true})   // {id: {id, name, avatarUrl, color, isMe, roles}}
  await user.search(q, {familiar: true})           // people to pick: [] here
Names are "" on magpie (there is no account to name): show name || "You" or "Someone", and tell people apart by color or avatarUrl.`},
	{"artifact", `artifact: the page saves itself, as the artifact's newest version. Use it for a page that is the record (a checklist, a board, a plan edited in place); data kept apart from the page is db.
Declare {"artifact": {}} ({"artifact": {"publish": false}} keeps the page from saving itself; {"artifact": {"search": true}} adds artifact.search()). "self" is its former name and works the same.
  const artifact = await claude.use("artifact")
  await artifact.publish(html)   // a whole document, doctype first: every open view reloads to it
  await artifact.publish({"data.json": JSON.stringify(state)})   // files by path: the page keeps running
     // a file is a string, a Blob, {content, contentType, ifMatch: sha256 | null}, or null / {delete: true}
     // answers {version, changed?, shas?}
  await artifact.metadata([id1, id2])              // {ref: {id, title, type}}
  await artifact.sync(fn)                          // diffs <artifact-sync id="..."> regions into surgical edits (live_doc)
  await artifact.search("plan", {cursor})          // when search: true declared: {entries: [{id, title, type}], cursor?}
Embed the state as data in the page you publish (JSON in a <script type="application/json">, each < written \u003c) and render from it; never serialize the live DOM. Publish after a viewer's action, never on load, and batch quick edits into one publish.
Codes: conflict (another view published first: this view reloads to it; don't retry), not_granted (also for the script the page's endpoints run: only you publish it), invalid_content, too_large (a publish carries at most 64 MiB: save big files over several; a file is at most 512 MiB, an HTML one 16 MiB, a version 1 GiB), revoked.`},
	{"assets", `assets: files people add to the page (images, video, PDF, fonts, CSV, text; 20 MiB each).
Declare {"assets": {}}.
  const assets = await claude.use("assets")
  const a = await assets.upload(blob)   // {id, url, sizeBytes, contentType}
  await assets.list()                   // {assets: [...], usage: {files, bytes, maxFiles, maxBytes}}
  await assets.delete(id)               // {deleted}; only on a viewer's deliberate action
Keep the id in db; show it at "/_blob/" + id (<img>, <video>, <a>; an SVG only in <img> or CSS). Never run an asset as code, CSS or HTML.
Codes: too_large, unsupported_type, quota_or_state (the artifact's assets are full), store_unavailable.`},
	{"sample", `sample: the page asks a model, through magpie's providers.
Declare {"sample": {}}, {"sample": {"images": true}} for images, or {"sample": {"webSearch": true}} (or {"webSearch": {"maxSearches": 5}}) for web search.
  const sample = await claude.use("sample")
  const r = await sample("Summarize: " + text, {onText: ({text}) => (out.textContent = text)})
     // sample.sample is an alias for sample; r.text, r.truncated; onText's text is the whole answer so far: assign it, don't append
  const v = await sample.json("Return {\"items\": [...]} for: " + text)   // the answer parsed
  await sample([{role: "user", content: "..."}, {role: "assistant", content: "..."}, {role: "user", content: "..."}])
  opts: {signal, modelTier: "quick" | "default" | "complex", effort: "low" | "medium" | "high", fast: "auto" | false,
         webSearch: true, images: [Blob], cache: false,
         tools: [{name, description, inputSchema, execute: async (input) => smallResult}]}
  await sample.limits()   // {maxPromptBytes, tools: {maxCount}, modelTiers, images?, webSearch?}
Each call is memoryless: send the instructions, the data and the format the page wants every time. Answers are kept 5 minutes for the same input (cache: false for a chat). Call it on a viewer's click, not on every keystroke.
Codes: rate_limited (back off; never loop), invalid_json (r.text has what came), cancelled, prompt_too_large, image_rejected, images_unavailable, sampling_disabled (no provider in magpie), upstream_error.`},
	{"comments", `comments: the viewer comments on the page, pinned to its elements, and can send a comment to you (the agent that published it), which answers in the thread. The viewer's comment mode, pins and threads are drawn by magpie's viewer around the page; the page only adds ways in.
Declare {"comments": {"composer_only": true}} for openComposer and anchorFor alone, {"comments": {}} for the calls that write too, or {"comments": {"customAnchors": true}} to add customAnchors() and ui(). WRITE-ONLY: never build the page's own list of comments; the viewer shows every thread.
  const comments = await claude.use("comments")   // null in a shared copy
  await comments.openComposer({element: el})   // or {range}: the viewer's composer at el; {opened}
  const anchor = await comments.anchorFor(el)   // {path, x, y}
  const off = comments.onSendToClaude(async (req, {signal}) => ({handled: false}))
     // req: {text, anchor, label} when the viewer sends a comment; {handled: true, reply} answers it from the page
  await comments.create({anchor, text})          // {threadId, commentId}
  await comments.reply(threadId, text)           // {commentId}
  await comments.sendToClaude({anchor, text})    // or {threadId, text}: opens the composer filled in; the viewer presses Send
  await comments.canSendToClaude()               // "available", "no_session" or "off"
  await comments.resolve(threadId, true)
  await comments.delete(threadId)
  const ca = await comments.customAnchors({mode, threads, reveal, composing?, claude?, move?, pinsOutsideMode?})
     // when customAnchors: true declared: {compose, open, placed, domAnchor, enterMode, exitMode, openClaude, stopClaude, release}
  const ui = await comments.ui({change, move?})  // when customAnchors: true declared: {set, focus, domAnchor, release}
Call the writing calls on a viewer's click, never on load: the first one asks the viewer, and waits for their answer. Text is 1 to 4096 bytes of UTF-8, newlines and tabs but no other control characters. Mark parts that take no comments with data-uncommentable, and the element a comment should pin to with data-comment-target.
Codes: invalid, not_granted, not_found, consent_required (the viewer didn't allow the page to comment as them, or didn't send it; keep the draft), claude_unavailable, unavailable.`},
	{"downloads", `downloads: the page hands the viewer a file it made (an export, a CSV, a picture of a chart). magpie's viewer asks them first, one file at a time, and they may say no.
Declare {"downloads": true}.
  const downloads = await claude.use("downloads")   // null in a shared copy: hide the button
  await downloads.save({filename: "plan.csv", data})   // {status: "saved"}
     // data: a string (saved as UTF-8), a Blob, an ArrayBuffer or a typed array; at most 64 MiB
Call it on a viewer's click. The extension decides the type and is one of gif png jpg jpeg webp mp4 webm txt json md docx pptx epub csv ics ttf html svg pdf xlsx zip fig. The name is cleaned (no path, no invisible characters, at most 240 bytes).
Codes: declined (the viewer said no: leave it), rate_limited (another file is waiting), rejected_extension, not_signed (mov), too_large, bad_request, request_unknown, unavailable (open the page in its own tab).`},
	{"tts", `tts: the page reads text aloud to the viewer, in one of four voices, through the text-to-speech model of a provider in magpie. magpie's viewer shows a Stop while it reads; Escape stops it too.
Declare {"tts": {}}.
  const t = await claude.use("tts")   // null in a shared copy: keep the text on screen, hide the speaker
  await t.speak(text)                 // plain text, 1 to 2000 characters; resolves {playedMs} once spoken
  await t.speak(text, {voice: "airy", rate: 1.2, language: "es-MX"})   // voices: buttery (default), airy, glassy, rounded; rate 0.7 to 1.5
  await t.speak([{text, voice, language, id}, ...])   // up to 100 lines as one reading: a paragraph or one speaker's turn each
  await t.add([...])                  // appends to the reading, or starts one
  t.active()                          // synchronous boolean
  await t.voices(); await t.languages()
  await t.soundButton(el, {tone: "light" | "dark"})   // mounts/unmounts (null) a shell mute toggle over el; resolves boolean
  await t.mute(); t.onSound(({drawn, on}) => ...)
  t.onState(({state, reason}) => ...)   // "starting", "speaking", "paused", then "idle" with completed, stopped, replaced, viewer_stopped, hidden, time_limit...
  t.onLine(({line, id}) => ...)       // as each line starts
  t.onPosition(({ms, line}) => ...)
  await t.pause(); await t.resume(); await t.stop(); await t.setRate(1.1)
Call speak on a viewer's click: before they have clicked or typed in the page it rejects no_gesture. A new speak replaces the reading; when the reading stops, every pending call rejects stopped (its .reason says why), so stop adding. Speak only what the viewer asked to hear.
Codes: invalid_argument, no_gesture (.retryAfterMs after the viewer stopped one), stopped, rate_limited (.retryAfterMs), not_granted, unavailable (no speech model in magpie, or open the page in its own tab), upstream_error.`},
	{"dictation", `dictation: the viewer's speech as text, through the speech-to-text model of a provider in magpie. magpie's viewer holds the microphone, asks the viewer once for each artifact, and shows Listening and a Stop; the page gets the words, never the sound.
Declare {"dictation": {}}.
  const d = await claude.use("dictation")   // null in a shared copy or a browser that can't record: hide the mic, keep typing
  btn.onclick = () => d.start().catch(e => ...)   // on the click itself, nothing awaited first; resolves once listening
  d.start({language: "es"})                 // the speaker's language, if the page knows it
  d.onPartial(({text}) => ...)              // a live guess, replacing the last; "" once it settles
  d.onFinal(({text}) => ...)                // a settled phrase to append, with the space that joins it
  d.onState(({state, reason}) => ...)       // "starting", "listening", "finishing", then "idle" with stopped, viewer_stopped, hidden, time_limit, not_granted...
  await d.stop()                            // resolves after the last words
  d.active()
A session ends after 60 minutes (time_limit). Escape, the viewer's Stop or a hidden page ends it too.
Codes: invalid_argument, no_gesture, not_granted (the viewer said no: keep typing, don't ask again), dismissed (may be retried on a later click), stopped (.reason), unavailable (no speech-to-text model in magpie, or open the page in its own tab), rate_limited, upstream_error.`},
	{"mcp", `mcp: the tools of MCP servers in the Library on this computer, called as the viewer. The viewer is asked once for each server, on the first call that needs it; tokens never reach the page.
Declare {"mcp": {"servers": [{"server": "github", "tools": ["list_issues", "create_issue"]}]}} (and optional "artifactServers": [{"server": "calc", "artifact": "<id>", "tools": ["post_eval"]}] to expose another artifact's endpoints as MCP tools): each server by its name in the Library (or "host:<name>", the name with anything outside A-Z a-z 0-9 _ - as _), and only the tools the page calls. Add "resources": true or "prompts": true beside the tools of a server in the Library whose resources or prompts the page reads (tools may be [] then): the viewer is told it can read all of them. Keep it short: the viewer allows one call, always allows one tool, or allows all that the entry says, and is asked again when a later version says more.
  const mcp = await claude.use("mcp")       // null in a shared copy: render the page without it
  const r = await mcp.callTool("github", "create_issue", {title: "Bug"})   // an action, once, on the viewer's click
  r.payload                                  // structuredContent, else the first text parsed as JSON, else that text; r.content has every block
  const off = mcp.watchTool("github", "list_issues", {state: "open"}, (ev) => ev.type === "data" ? render(ev.result.payload) : showError(ev.error), {refetchInterval: 60000})
  off()                                      // data to show: replays the cache at once (ev.result.cache = {storedAt, revalidating}), refreshes, polls at most every 30s
  await mcp.invalidate("github", "list_issues")   // after a write: cached reads and watches refetch
  const {servers} = await mcp.listTools()    // [{server, authStatus, tools: [{name, description, annotations}]}]; one not asked about yet: "unknown", names only
  const gh = await mcp.server("github"); await gh.list_issues({state: "open"})   // resolves the payload
  await mcp.describeTool("github", "list_issues")   // {inputSchema, outputSchema?} once the viewer allowed the server
  await mcp.listResources("github"); await mcp.readResource("github", uri); await mcp.listPrompts("github"); await mcp.getPrompt("github", name, args)   // only with resources: true, prompts: true in the manifest
Never guess a tool's input: read describeTool, or the tool's schema where you can see it, else say so when you publish.
A tool marked readOnlyHint is cached ({cache: {staleTime, gcTime, refresh}} tunes it, {cache: false} turns it off); a write is never cached and never watched. Input is plain JSON, at most 1 MiB; when assets or files is also declared, file arguments ({$file: assetId | {asset, encoding?} | {path, encoding?}}) are resolved server-side (listTools() reports fileArgs: true).
A tool's failure rejects tool_error (.result is the whole result). A watch never asks the viewer: its handler gets approval_required until a callTool or permissions.request(["mcp:github"]) is allowed.
Codes: not_in_manifest (outside the manifest, or the viewer said no: show that section as not allowed), server_not_connected (no such server in the Library), blocked_by_policy (the Library keeps it from this agent), approval_required, tool_error, server_unavailable (.retryable: retry a read once), upstream_error (.retryable, .retryAfterMs when the viewer didn't answer yet), bad_request, cancelled (an AbortSignal fired; the tool may have run), rate_limited (.retryAfterMs), capability_disabled. Retry only .retryable errors, and a write only on a new click.`},
	{"files", `files: the files of the folder you work in, read by the page on this computer. magpie's viewer asks the viewer once for each artifact, naming the folder; the page never chooses it.
Declare {"files": {}}: the folder is the one you publish from, kept by the versions after it. {"files": {"project": "/abs/path"}} names another folder (a Claude project id such as "chan_..." means yours). Never the home folder, a disk's root or a folder holding home; .git is left out.
  const files = await claude.use("files")   // null in a shared copy or another tab: hide it
  const {entries, cursor} = await files.list({path: "src", recursive: true})   // [{path, isDirectory, size}], 500 a page; pass cursor back for more
  const {bytes, size, revision} = await files.read("README.md", {offset: 0, length: 65536})   // bytes is a Uint8Array, at most 25 MiB a call
  new TextDecoder().decode(bytes)
  await files.download("dist/report.pdf")   // asks the viewer to save it; programs and scripts (.exe, .js, .sh, .bat …) are refused
  const tools = await files.asSampleTools()   // list_project_files and read_project_file for sample's tools (declare sample too)
Call it on a click or after load, never in a loop. Don't copy what you read into db, assets or a version unless the viewer asks: whoever opens the page reads those.
Codes: not_found (no such path, or outside the folder), not_granted (the viewer said no: hide it), changed (the file changed while it was saved: try again on a new click), rate_limited (.retryAfterMs), too_large (over 512 MiB to save), declined (the viewer didn't save it), bad_request, unavailable, capability_disabled.`},
	{"room", `room: whoever has the page open right now (every tab of it on this computer, and the visitors of a shared link), for moments and presence: cursors, who is here, a move in a game, "next slide". Nothing is kept and a message can be lost, so state a late joiner needs goes in db, and the page works alone.
Declare {"room": {}} (add {"followView": true} for room.follow()). Sending on a topic needs level admin unless the declaration opens it: {"room": {"topics": {"move": "interact"}}} lets a shared link's signed-in visitors send on move (never open one to "view").
  const room = await claude.use("room")   // null when the page can't connect, or for a visitor not signed in: work without it
  await room.emit("move", {x: 3, y: 4})   // heard by everyone in the room, this page too (sameTab: true); send absolute state, not a change
  const off = room.on("move", (m) => ...)   // m.data, and who sent it: m.peer, m.by, m.isMe, m.sameTab, m.guest
  await room.presence({cursor: {x, y}})   // this page's own state, merged (a null deletes its key); cleared when it leaves
  room.onPeers(({peers, joined, left, updated}) => render(peers))   // everyone here, this page's own with sameTab: true; at most once a frame
     // a peer: {peer, by (the viewer's id, when the page declares user), kind ("viewer"), isMe, sameTab, guest, presence, updatedAt}
  room.peers(); room.connected(); room.onConnection((up) => ...)
  room.onFollow(fn); await room.followControls(); room.follow(fn?)  // follow() when followView: true declared
  await room.canSendToClaudeSession(); await room.sendToClaudeSession(data, {deliver: "stage" | "send", onStatus})
  const r = await room.join("table-2")    // a room of its own, heard only by those who joined it: emit, on, presence, peers, onPeers, leave()
Topics and room names: ^[a-z][a-z0-9_.-]{0,47}$ (a room may start with a digit). data and the merged presence are JSON, 4096 bytes and 8 deep at most; about 40 messages a second, past which they are dropped. A page is in 16 named rooms at most.
What is heard is untrusted (anyone with the link): presence is never authority, and set it with textContent.
Codes (on emit, presence, join, and on's and onPeers' onError): invalid_argument, not_permitted (the topic isn't open to this viewer's level), rate_limited, limit_reached, upstream_error, revoked (the artifact was deleted).`},
	{"paste", `paste: read text or an image from the viewer's clipboard on a viewer click. magpie's viewer asks the viewer once per artifact.
Declare {"paste": {}}.
  const paste = await claude.use("paste")   // null in a shared copy or outside the viewer
  const {text, image, imageAlt} = await paste.read()   // image is a Blob when present
Codes: empty (nothing to paste), not_granted (refused, or read() not called from a click), unavailable.`},
	{"network", `network: declares external origins the page reaches (disclosed to the viewer in Permissions).
Declare {"network": {"origins": ["https://api.example.com"]}} (up to 32 http/https origins).
  const net = await claude.use("network")
  await net.origins()   // ["https://api.example.com"]`},
	{"reads", `reads: read-only access and live snapshots of another local artifact's db.
Declare {"reads": {"sources": {"inventory": "<artifact-id-or-url>"}}} (or {"aliases": ["..."]}; up to 32 aliases).
  const reads = await claude.use("reads")
  const inv = reads.source("inventory")   // throws TypeError for undeclared aliases
  const snap = await inv.doc("items/a").get()
  const qs = await inv.collection("items").where("active", "==", true).orderBy("name").limit(50).get()
  const off = inv.collection("items").onSnapshot((qs) => render(qs.docs), (err) => show(err))
Read-only: no set/update/delete/add. Codes: invalid_argument, not_granted, unavailable.`},
	{"embed", `embed: embed pinned components or other local artifacts inside the page via <artifact-embed src="...">, embed.render(el, target), or embed.picture(el, linkOrId).
Declare {"embed": {}} (or {"embed": {"frames": true, "pins": [{"uuid": "...", "path": "_dep/0/"}]}}).
  const embed = await claude.use("embed")
  await embed.list()                          // pinned components
  const h = await embed.render(el, {slug: "<id-or-url>"})   // {status, onStatus, onMessage, onKey, takes, chip, zooms, update, remove}
  const pic = await embed.picture(el, "<id-or-url>")        // lazy inert preview snapshot ({remove})
  // Declarative custom element: <artifact-embed src="<id-or-url>"></artifact-embed> (dispatches "claude:embed" with detail.state: loading|ready|error|unresolved)`},
	{"ui", `ui: native viewer controls and custom elements (<claude-share>, <claude-comment>, <claude-people>, <claude-header>, <claude-composer>) bridged to the viewer shell.
Declare {"ui": {}} (add {"composer": true} for <claude-composer>).
  const ui = await claude.use("ui")
  const ctl = await ui.comment({at: btn, change: (s) => ...})   // {set({open, menu, list, avoid}), release()}
  await ui.share({at: btn, change: (s) => ...})
  await ui.people({at: btn, change: (s) => ...})
  await ui.composer({in: host, grows: "up", change: (s) => ...})`},
	{"trace", `trace: provenance tagging for DOM elements and canvases (data-path, data-field, and lazy data-trace-* attributes when inspecting).
Declare {"trace": {}}.
  const trace = await claude.use("trace")
  trace.shows(docRef, "title").on(el)
  trace.from([refA, refB]).writes(outRef).with({label: "Total"}).on(el)
  trace.inspecting(); const off = trace.onInspect((on) => ...)`},
	{"session", `session: persistent per-artifact multi-turn AI conversation threads backed by magpie's providers.
Declare {"session": {}}.
  const session = await claude.use("session")
  const chat = session.open("main")   // omit thread name to see all threads
  const off = chat.onMessages((msgs, problem) => render(msgs))   // live streaming updates
  await chat.warm()
  await chat.send("Summarize the board")
  await chat.stop()
Codes: invalid_request, rate_limited, unavailable, upstream_error.`},
	{"endpoints", `endpoints: custom OpenAPI HTTP endpoints backed by a sandboxed JS handler (_endpoints.js or entry) running in-process in moejs (zero host/Node module access) with eventloop timers, Web Crypto (randomUUID/getRandomValues/subtle SHA & HMAC), TextEncoder/TextDecoder, URL, db access, per-artifact secret ctx.env, SSRF-safe fetch strictly scoped to capabilities.network.origins, binary/SSE Response & FormData support, and declarative schedules (endpoints.schedules).
Declare {"endpoints": {"openapi": "3.1.0", "paths": {"/items": {"get": {}, "post": {}}}, "schedules": [{"name": "sync", "everySeconds": 300, "path": "/items", "method": "POST"}]}}.
  const ep = await claude.use("endpoints")
  const spec = await ep.openapi()
  const res = await ep.fetch("/items", {method: "POST", query: {filter: "open"}, body: {name: "Milk"}})   // standard Response (JSON, text, binary ArrayBuffer, or SSE ReadableStream; body also accepts FormData/Uint8Array)
Codes: invalid_request, not_granted, tool_error, cancelled, upstream_error.`},
	{"server", `server: local-first sync engine with journal, offline unsent queue, computed projections, OT concurrent text splices, scoped files, and lazy/digest/capture/follow sub-modules.
Declare {"server": {}} (optional {"entry": "_server.js"}). Everyone who has the page has the same state, and sees each op; what is one viewer's own goes in db, with rules. At most 256 KiB a text or file, and 8 MiB in all.
  const srv = await claude.use("server")
  await srv.journal.append({kind: "set", key: "count", value: 1})
  srv.computed.get("count"); srv.unsent.count(); await srv.sync()
  await srv.text.splice("notes", 0, 0, "Hello"); srv.text.onChange("notes", fn)
  await srv.files.put("draft.txt", "hi"); await srv.files.list()
  await srv.lazy.load("count"); await srv.digest.hash(); const snap = srv.capture.snapshot(); await srv.capture.restore(snap); srv.follow.follow(peerId)
An op refused for good (over a limit) leaves the queue, and srv.sync() fails with its code.`},
	{"call", `call: full-duplex voice conversation session over Realtime WebSocket (OpenAI/Qwen/OpenRouter Realtime or Gemini Live with barge-in, server VAD & PCM16 streaming, going on in typed turns, answered aloud, when there is no such model or its connection ends), with page tools, audio/screen/camera sharing, and live events.
Declare {"call": {}} (optional {"voice": "buttery" | "airy" | "glassy" | "rounded", "canShare": true}).
  const call = await claude.use("call")
  await call.start({prompt: "You are a helpful tutor", voice: "buttery", tools: [...]})
  call.onState(({state}) => ...); call.onUser(fn); call.onReply(fn); call.onReplyText(fn); call.onWord(fn); call.onError(({code, message}) => ...); call.onEnd(fn)
  call.onSwitch(({mode, message}) => ...)  // "pipeline": the microphone isn't heard any more, and why; show a text field for call.type
  await call.type("Hello"); await call.interrupt(); await call.mute(true); await call.share("screen"); await call.end()
magpie's viewer holds the microphone, asks the viewer once for each artifact and shows the call with Mute and Hang up; the page gets the words, never the sound. Until they allow it, or while they muted it, call.mute(false) answers true: the call goes on by call.type, so give the page a text field too.
A reply without its voice still comes as onReplyText; onError says why it wasn't spoken, or why the microphone didn't open, and the viewer sees it over the call's bar.`},
	{"desktop", `desktop: native Magpie standalone desktop window & OS bridge with 3-tier permissions (Default / App / Full Computer Access).
Declare {"desktop": {}} (optional {"title": "...", "width": 1000, "height": 700}).
  const d = await claude.use("desktop")
  await d.fs.writeFile("state.json", "{}"); await d.os.platform(); await d.window.setBounds({width: 900, height: 640})
  await d.notification.show({title: "Done", body: "Saved"}); await d.screen.getAllDisplays()
  await d.dialog.showOpenDialog({title: "Pick", multiple: true}); await d.clipboard.writeText("hi")
  await d.shell.openPath(p); await d.globalShortcut.register("CmdOrCtrl+Shift+K", fn)
  await d.Menu.setApplicationMenu([...]); await d.tray.set({title: "App"}); await d.app.dock.setBadge("3")
  d.childProcess.exec("echo hi"); d.pty.spawn("sh", []); await d.install.request()
A relative path is in the page's own folder (512 MiB), at every tier. App adds the project's folder of {"files": {}}: all of it but .git to read, no hidden file to write; shell.openPath opens pictures, media, PDF and text. Full adds every path, childProcess and pty; commands end when the viewer takes Full back or closes the page. Shortcuts, the tray icon and the Dock badge and icon end with the page too: set them again when it opens.
Below Full, the clipboard is written (writeText, and clear with App) only when the viewer clicks, so call it from the click, and read (App) as with paste: the viewer is asked once, then it too needs a click. One dialog (App) is open at a time: EBUSY for another.
A global shortcut needs Cmd, Ctrl or Alt, or is F1 to F12; register gives false for any other key, and for one that is taken.
A call the tier doesn't cover rejects with EPERM: ask with d.permissions.request("app" | "full"). install.request asks the viewer the first time; EPERM when they say no. While the viewer is asked something, the window looks plain (opaque, not on top) and setBounds, place, show, hide, print, dialogs and Menu.popup reject with EBUSY; what the page set comes back after. A window is at least 360 x 280.
Menu.popup takes the one dialog's place and resolves when the menu has closed; a question closes it. A menu holds 256 items, 5 deep, a label 200 characters on one line, the badge 16. More than 6 menus or 10 notifications in a row reject with EBUSY: one more every 2 and 3 seconds. An icon (Dock, tray) is a PNG, JPEG, GIF or WebP of at most 1024 px a side. desktop is null for a viewer on another computer.`},
	{"permissions", `permissions: built in, never declared.
  const p = await claude.use("permissions")
  await p.state("db")          // "granted" for what the page declared, else "unavailable"
  await p.state("dictation")   // "prompt" until the viewer answers, then "granted" or "denied"
  await p.state("camera")      // browser device permissions (camera, microphone, geolocation, midi, motion, screenshare, speech) and paste: "prompt" | "granted" | "denied"
  await p.state("mcp:github")  // the same for one MCP server; "mcp" is every server in the manifest
  await p.state("files")       // the same for the project's files
  await p.request(names)       // asks for what is still "prompt" (dictation, paste, device permissions, files, comments, MCP servers); never rejects
  await p.manage()             // opens the Permissions panel and resolves when it closes; on a button, never on load
Declaring camera, microphone, geolocation, midi, motion, screenshare or speech gates the browser API through viewer consent and delegates iframe permissions upon grant. "prompt" means go ahead: the first call asks. A "denied" is final: branch on it, never ask again.`},
}

// GuideNames are the capabilities the guide covers, in its order.
func GuideNames() []string {
	var out []string
	for _, c := range guideCaps {
		out = append(out, c.name)
	}
	return out
}

// Guide is the guide for names, every capability when there are none;
// "self" is artifact's. An error names one it doesn't know.
func Guide(names []string) (string, error) {
	return GuideWithType(names, "")
}

// GuideWithType returns the capability guide and, when typeID is non-empty
// (or "types" is requested), appends the Artifact Types Ecosystem reference.
func GuideWithType(names []string, typeID string) (string, error) {
	wantTypes := strings.TrimSpace(typeID) != ""
	var want []string
	for _, n := range names {
		n = strings.ToLower(strings.TrimSpace(n))
		if n == "self" {
			n = "artifact"
		}
		if n == "types" {
			wantTypes = true
			continue
		}
		if n == "" || slices.Contains(want, n) {
			continue
		}
		if !slices.Contains(GuideNames(), n) {
			return "", fmt.Errorf("%q isn't a capability a page here has; they are %s", n, strings.Join(GuideNames(), ", "))
		}
		want = append(want, n)
	}
	var b strings.Builder
	if len(want) > 0 || !wantTypes {
		b.WriteString(guideIntro)
		for _, c := range guideCaps {
			if len(want) == 0 || slices.Contains(want, c.name) {
				b.WriteString("\n")
				b.WriteString(c.text)
				b.WriteString("\n")
			}
		}
	}
	if wantTypes {
		tg, err := FormatTypesGuide(typeID)
		if err != nil {
			return "", err
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(tg)
	}
	return b.String(), nil
}
