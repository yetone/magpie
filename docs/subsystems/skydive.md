# Skydive

A client for ChatGPT's desktop model, which watches a Mac's screen and uses
its mouse and keyboard. The user types or says a task in a small window that
floats over the others. All of a session goes through magpie's gateway: its
offer, on a ChatGPT account, and then the picture, the sound and the model's
commands. The gateway is the far end the engine connects to, and has a
connection of its own to OpenAI, so it keeps what was typed and done and masks
what is typed ([A Skydive session's offer](gateway-routing.md#a-skydive-sessions-offer)).

Any other model magpie serves that sees images can work the screen in its
place, over the same protocol ([Another model](#another-model)). What the rest
of this page says of a session holds for both, but where it names one.

Only in a Mac build with cgo (`skydive.Available`). In the window it is a
plugin to install (`Optional`, [plugin runtime](plugin-runtime.md)): until
then the sidebar has no Skydive. Installed, it is still off until the user
turns it on. The gateway's proxy below doesn't depend on the plugin.

## Parts

| Part | Where | What it does |
| --- | --- | --- |
| Engine | [`internal/skydive`](../../internal/skydive): `engine.go`, `exec.go`, `drawing.go`, `peer.go`, `native_darwin.*` | A process of its own: magpie's binary run as `skydive-engine` (`EngineCommand`), or [`app`](../../internal/skydive/app) where magpie.app holds that. Captures the screen and the microphone, holds the WebRTC connection, does the commands, watches the user's own input. |
| Engine's app | [`app`](../../internal/skydive/app), `child_darwin.go` (`Own`), [`build/darwin/skydive`](../../build/darwin/skydive), [`internal/farend`](../../internal/farend) | "magpie Skydive", a program with the engine alone, signed as an app of its own in `magpie.app/Contents/Helpers`. `make app SKYDIVE_APP=1` puts it there; releases don't yet (#11191). |
| Client | `client.go`, [`live`](../../internal/skydive/live) | In the app. Starts the engine, posts its offer to the gateway, keeps the `View` that the window shows, reads the allowance. |
| Bridge | [`bridge`](../../internal/skydive/bridge) | In the gateway. Ends the engine's connection and has its own to OpenAI: passes the picture and the sound on, and gives each data channel message to the gateway first. |
| Driver | [`driver`](../../internal/skydive/driver) | In the gateway, for a session another model works. Has the model do the task a picture at a time. |
| Turns | [`turn`](../../internal/skydive/turn) | The events such a session has beside ChatGPT's. The engine and the driver both import it, and it imports nothing of magpie's. |
| Relay | [`relay`](../../internal/skydive/relay) | In the gateway, for a session the bridge can't be the far end of. Carries its packets sealed. |
| Window | [`internal/gui/skydive.go`](../../internal/gui/skydive.go), `skydive_darwin.go`, `assets/plugins/skydive/window.*` | A floating panel that doesn't take the front app's place, its shortcut, and when an unused session ends. |
| Page | [Plugin runtime](plugin-runtime.md), `plugins/skydive` | The switch, the permissions and the settings. |

The engine speaks JSON lines, `Order` in on stdin and `Note` out on stdout.
It holds no secret and does no HTTP: the client posts the offer. Its
environment is stripped of keys (`TestSpawnKeepsKeysOut`). It is a process of
its own since macOS reads the Screen Recording grant once a process, and a
hung capture can then be ended without the app.

Whoever starts the engine holds its stdin, and with it the screen and the
keys. So it runs only where macOS holds another process responsible for it
(`proc.AnswersForItself`), as the app is for its own: it then has that one's
grants and no more. Opened through macOS (`open magpie.app --args
skydive-engine`) or started to answer for itself, it would have magpie's
grants, and it ends at once (`TestEngineTakesNoOrdersOnItsOwn`). A trial by
hand is started from a terminal or by the app, not through `open`.

The engine's app is the other way round. magpie starts it to answer for
itself (`proc.StartOwn`), so macOS gives the screen and the keys to
`com.yetone.magpie.skydive`, not to magpie and what magpie starts. Anybody can
start it, so it asks who gives the orders before it takes any
(`magpieOrders`, `farend.Check`): its stdin has to be one end of a socketpair
whose other end was made and is held by a running `com.yetone.magpie` of the
same signing team, under the hardened runtime and with no debugger. A pipe, a
file, a listening address, an end that another program was given and a magpie
that others can put code into are refused
(`TestOwnEngineTakesMagpiesOrdersAlone`, `TestAnEndHandedOver`,
`TestAConnectionToAnAddress`, `TestAnotherProgram`).

`live.spawn` starts it when it is beside a signed magpie (`ownApp`), and then
nothing else: refused, it doesn't fall back to the engine in magpie. It starts
in `/`, as macOS starts an app: a program that answers for itself is asked
about before it may read a removable volume or the user's Documents, a folder
it was started in included, and waits until the user answers. So it does once
where magpie.app itself is on an external drive. A magpie
with another home folder than the user's own (a trial, a test) doesn't start
it (`TestOwnEngineNotForAnotherHome`). None of this is a wall against a
program that runs as the user and writes magpie's settings: it can choose the
model, and a session still waits for the user's own words. An unsigned build
has no team to ask for and keeps the engine in its own binary
(`TestOwnAppNeedsASignedMagpie`).

`/api/skydive…` answers only the app's own windows (`skydiveDesk.from`,
`appPageOnly`): not a browser's page, `magpie web` or another computer
(`TestSkydiveOnlyInItsWindow`).

## A session

`connecting → ready ⇄ working`, with `yielding`, `reviewing` and `paused`
beside them, then `ended`.

- What the user types is held until the model has `session.created` and a
  whole picture of the right display, or 2s have gone by (`begin`, `say`;
  `TestTaskWaitsForThePicture`, `TestWordsWaitForThePicture`). Texts go in the
  order they were typed.
- **The model is shown the screen only while something is asked of it**: from
  what the user types, or the microphone's opening, to its own
  `computer.stop` (`Engine.Watched`, `wake`, `rest`;
  `TestNothingAskedNothingShown`, `TestListeningIsShown`). A window that is
  only open sends no picture, and is ready without one. The screen is captured
  all the while, so that the first picture goes out as the user's words come,
  but nothing is encoded (`sdGoWatched`). A model that ends a task without
  `computer.stop` goes on being shown it: ChatGPT ends one only for a client
  that keeps [what it remembers](#what-is-remembered). A display chosen meanwhile is told of
  with the next task (`TestDisplayChangesWhileNothingIsAsked`).
- **ChatGPT's session is connected before it is asked for**: when the window
  gets the keyboard, and again as words are typed if that one is gone
  (`skydiveDesk.ahead`, order `ahead`, `Engine.connectAhead`;
  `TestSkydiveConnectsAhead`). Connecting took 2.3s of the 2.9s before the
  first command (measured). Until it is asked for, the screen isn't captured,
  the user's input isn't watched, nothing is sent, and no view shows it; the
  client only logs one that fails (`TestAhead`, `TestClientAhead`). The offer
  carries what every session's does: the instructions, the folder, and, when
  the server asks, [what is remembered](#what-is-remembered). So these reach
  OpenAI when the window is opened, not when the first task is given.
  - The next `start` takes it over if it was offered with the same model,
    display, drawing tools and context (`unasked.fits`,
    `TestAheadOfAnother`); one that wasn't is ended and another offered. A
    choice changed on the page, or what is remembered forgotten, ends it at
    once (`skydiveDesk.unasked`).
  - Turning masking on ends it as it ends any session begun without: the
    gateway sends no more of its words and closes it
    ([masking](gateway-routing.md#a-skydive-sessions-offer)), and the next task
    has a new one.
  - Nobody asks for it within a minute: it ends (`aheadFor`). One that fails
    is not tried again for 5 minutes (`aheadAgain`); a `start` is, at once,
    and says what is wrong.
  - A setting that it was offered with changes: it ends (order `unasked`). The
    client drops that order when the user has a session on, so one asked for in
    the same moment goes on (`TestClientUnasked`).
  - It never asks macOS for a permission, and there is none for another model
    (`TestAheadOfNothing`).
  - It isn't begun before the capture runs, so a capture that fails then is
    still tried again with the same words (`arrived`,
    `TestClientAheadNoPicture`).
  - The account's use may be read before the task comes. It is kept until
    then, and a task given past half of it waits, paused (`Client.reading`).
  - The gateway counts one nobody asked for as any session: a row in
    Requests without tokens.
- The bridge saves three round trips to OpenAI, 0.6s of a real session's start:
  - Its offer says how its SCTP begins (`a=sctp-init`), and OpenAI's answer
    does too, so the two ask each other nothing (`associate`;
    `TestSCTPAgreedInTheOffer`). An answer that doesn't say gets the usual
    handshake. How the engine's begins is never passed on.
  - The engine is told its channel is open as soon as it opens it, not when
    OpenAI says so. OpenAI's own word is dropped (`tell`;
    `TestChannelOpenAtOnce`). A channel whose messages may come in any order
    waits.
- What an engine or another client sends the bridge is bounded. An offer whose
  section doesn't say what it is ("m=audio" alone) is refused before a socket
  is opened for it (`describe`; `TestOfferOfHalfASection`). Answers to an end
  that takes none wait for it, and nothing more of its is read until then
  (`answer`; `TestAnswersWaitForTheClient`). A channel is opened once
  (`TestChannelOpensOnce`).
- What a session starts in the gateway's process outlives the request that
  opened it, so net/http recovers none of it. A panic in the bridge or the
  relay ends that session, one in a task or a transcription ends that, and
  none ends magpie ([`internal/skydive/contain`](../../internal/skydive/contain);
  `TestASessionThatPanicsEndsAlone`, `TestARelayThatPanicsEndsAlone`,
  `TestAModelThatPanics`, `TestATranscriberThatPanics`,
  `TestAnEarThatPanicsEnds`). `TestSessionsStartNothingLoose` fails when one
  of these packages starts a goroutine without it.
- `working` lasts while commands come and for 6s after (`atWork`).
- Commands are done one after another. What came of them is told in events of
  up to 16 (`atOnce`): the server confirms each event with a failure in it and
  refuses those past about 35 not yet confirmed, which were lost when a stop
  gave up 59 commands at once (`TestManyResults`).
- The model sends a move and the click there as two commands, before it has
  heard of either. When the move wasn't done, what was to be done where the
  pointer is fails with the same code: it would land wherever the pointer
  happens to be (`Executor.Run`; `TestClickAfterTheMoveThatFailed`).
- Every picture of the video says when it was taken, in an SEI message inside
  its H.264 that the bridge passes on unread (`timed`, `stime.go`;
  `TestVideoSaysWhen`, `TestPictureTimeIsSent`). The model's commands name the
  picture they were decided on by that time (`input_video_capture_ntp_ms`),
  which is what tells one decided on before the user's last input from one
  after it. Without it, 635 of the 887 commands of 24 sessions named none.
- **The model may ask to see the screen closer** (`computer.inspect`,
  `inspect.go`). The video is at most 1280 pixels wide. For this one the
  engine takes a single still of up to 1920 (`InspectFor`), from macOS's
  screenshot call and not the video's, and sends it as a whole picture of the
  same track, marked as a still in its time (`asStill`).
  - No other picture is sent from the ask until the server says the model has
    this one (`computer.inspect.started`, by the time it was taken), or 3s have
    gone by, which fails as `inspection_timeout` (`TestInspect`,
    `TestInspectFails`). The video then goes on with a whole picture.
  - What the model points at next is in the coordinates of the picture its
    command names, so the last few stills are remembered (`frameAt`,
    `TestCloserPictureSaysSo`).
  - A display with no more pixels than the video shows is skipped as
    `no_more_detail`. One asked for during another waits its turn, as every
    command does. One the model decided on before it saw the last still is
    answered by that one (`TestInspectAskedTwice`).
  - The context names both sizes. ChatGPT gives its model the command only
    from a client that says its version
    ([the offer](gateway-routing.md#a-skydive-sessions-offer)). Another model
    isn't offered it: it is sent stills as it is.
- `session.context` has the date, the picture's size, the folder to save in,
  the user's own instructions, and that the model is to ask with a label before it
  sends a message, pays real money or deletes for good what the user didn't plainly
  ask it to; what only counts inside a game needs no asking. ChatGPT's own model is
  told the pointer's speed too, and how to give a move one of its own, as ChatGPT's
  app tells it. It names neither magpie nor a limit of the vendor's (`TestContext`).
- The offer asks for `reasoning_effort: xhigh`, as ChatGPT's app does. On 12-24 the
  first command came 1.1s and 1.2s after the words with it, and 1.0s with `low`. What
  it takes of the account's allowance wasn't measured.
- **The model may draw over the screen** (`computer.ink`,
  `computer.annotations.clear`; `ink.go`): pens, a marker (`bg`), a rubber, a
  lasso (`selection`) and texts, each a whole stroke or down, move and lift.
  The offer names these two, and the server answers with `style_profile: ink`.
  Its other commands, a shape each (`drawing.go`), are done when they come.
  - A `Canvas` keeps the drawings, in points of the display the picture was of;
    the native half only shows them. A tool keeps its colour and size, since the
    moves of a stroke name neither (`TestInkDraws`, `TestInkGestures`).
  - What isn't the server's word but ours: a text goes once half of it is
    rubbed, a drawing is picked by half of it, a paste without a place lands
    beside the last, and a tool that names no colour is red (`TestInkErases`,
    `TestInkSelects`, `TestLassoPicks`).
  - **The model sees its drawings** in the picture, so it can put one right.
    They are the one window of ours that isn't left out (`filterFor`), from the
    first drawing on.
  - At most 256 drawings are kept, a stroke of at most 4096 points
    (`TestInkRefuses`). Another display's take the place of the last one's.
- `computer.confirm` (a timed "about to do this") is drawn when it comes, but
  the server hasn't sent it: of the extensions the client declared it kept
  `hangup` alone.
- A capture macOS doesn't start in time is tried once more in a new process
  (`Client.afresh`, `TestClientNoPicture`).

## Another model

The page's Model is ChatGPT's own, or one the user picks (`settings.Skydive.By`,
an id the gateway serves, a group's too). The client puts it in the offer's
`session.model`, and `turn.ByStills` says of that id which kind of session it
is, to the client and the gateway alike: ChatGPT's own are `sd-…` and nothing
else is.

ChatGPT's watches a video and acts as it sees. Any other is shown a picture,
says what to do, and is shown the next (`driver.task`):

`computer.still.request → computer.still → the model → computer.commands →
computer.command.results → computer.still.request → …`, till the model calls
`done`, which is `computer.turn.finished`. What the model says is told
without Markdown's marks, which the window would show as they are
(`TestSaysPlain`).

- **No video is sent.** The offer has `session.computer.stills`, which says the
  client gives pictures when asked, and the engine opens no encoder (`TestTurns`;
  `TestTurnsNotForChatGPT` holds ChatGPT's session to what it was). A picture is
  a JPEG of at most 1280 a side, in parts, since an event has at most 65536
  bytes (`TestStillParts`).
- **A picture is taken once the screen has kept still** for 150 ms since what
  the model did, or after 1.2s whatever moves (`settled`, `TestSettled`). A
  change of less than 1/400 of the picture doesn't count (`stillness`,
  `TestStillness`): a text cursor fades in and out without end, so each step in
  a text field took the whole 1.2s. The pictures themselves are compared, as
  ScreenCaptureKit's dirty rects are of the whole desktop, windows that aren't
  in the picture too, and there are some several times a second.
- **Every ask stands on its own**: the words of what was said and done so far,
  and the newest picture alone (`driver.ask`). So a long task costs no more a
  step than a short one, and no vendor's rule about an earlier turn is broken by
  leaving old pictures out. At most 60 lines are kept (`trim`, `TestLongTask`).
- **One answer has many actions**: the one tool that acts, `act`, takes a list
  of them (`unfold`, `TestManyInOne`). They are done in order without a picture
  between them. One that fails ends the rest, and the model is told which was
  (`TestNotDone`). There was a tool for each action before, and the model was
  told it could call several in an answer. gpt-6.2-sol never did, though asked
  twice as plainly: a click and the text for it were two answers, 3 s each.
- **A key can be held** (`TestHold`): `hold` leaves keys down through what
  follows, in the same answer and the next ones, until `release`, and `key` with
  `seconds` keeps one down that long. Each picture says what is held
  (`Still.Held`, from `Executor.Down`) and the ask tells the model, since a held
  key can't be seen. The engine lets everything go when the task ends
  (`finished`, `TestTurnsHoldAKey`): nothing else would until the next one.
- **Where a model points** is in the picture's pixels, or in thousandths of its
  sides for those that learned that (`GridOf`: Gemini, Qwen 3 and later, GLM-V),
  each by its maker's own documents (`TestGrid`). A model that is in neither
  list and misses by a steady factor belongs in the second.
- What the user says while it works is read before the next action, and Stop
  ends the ask the model is at (`TestUserSpeaks`, `TestStop`). A picture isn't
  given while the session is paused (`TestTurnsPaused`), and waits while the
  user has the mouse (`TestTurnsYield`).
- After 100 steps it asks whether to go on. An answer with nothing in it is
  asked for twice more (`TestFails`).
- The half-of-the-allowance pause and the ChatGPT account are ChatGPT's
  session's alone.
- What the model is told names neither magpie nor a vendor
  (`TestNamesNobody`).

### Talking to it

The user talks to another model as they do to ChatGPT's, over the same
connection, at any time and while it works. The model only reads, so two others
help it: one that writes down what is said, and the Mac's own voice.

- **The sound goes to the gateway** in the session's audio, as Opus. Its answer
  takes it (`a=recvonly`) when the user has a model that writes speech down and
  may use it (`skydiveHears`, `TestSkydiveVoiceTaken`), and else says
  `a=inactive`: the client then opens no microphone and says why (`turn.Hears`,
  `TestTurnsUnheard`).
- [`ear`](../../internal/skydive/ear) decodes it (`github.com/pion/opus`),
  cuts it where the user pauses (`cut.go`) and has each piece written down by
  the gateway's own `/v1/audio/transcriptions`, as a request of the same client
  (`skydive_voice.go`). So **what is said goes to that model's provider**, and
  is counted and limited there. Silence is sent to nobody.
- **It is written down in the user's language** (`skydive_speech.go`). A
  transcription model takes a few words of Chinese for Korean or Japanese
  (#11427), and one that is told a language writes that one whatever is
  spoken. So the offer says which languages the user has magpie and the Mac in
  (`session.speech.known`, never told to ChatGPT), a piece is first asked for
  with none, and only what comes back in Chinese, Japanese or Korean when
  theirs is another of the three is asked for once more, in theirs. A second
  answer that is no better leaves the first
  (`TestSkydiveHeardInTheirLanguage`). Someone whose Mac says nothing of the
  language they speak chooses it under Advanced (`session.speech.language`):
  it is then sent with every piece, unless the model refuses it
  (`TestSkydiveLanguageRefused`).
- **The words go the way typed ones go**, masked as those are. They stop the
  ask the model is at, so what is said while it works is heeded at once
  (`driver.Hear`). The client is told them (`input.audio.transcribed`) and
  shows them in the window, or why a piece couldn't be written down
  (`input.audio.failed`). They are in no record and no trace
  (`TestTurnsHeardIsNotTraced`).
- **What it says at the end is read aloud** to a user who talks to it
  (`readAloud`, `SDReader` in `native_darwin.m`), in a voice of the text's
  language, unless they are speaking (`TestReadToWhoTalks`).
- **They can speak over that.** The microphone hears the reading too, so
  nothing of it is sent meanwhile. How loud the reading comes back is learnt
  as it goes, and a sound twice as loud for a fifth of a second is somebody:
  the reading stops, and what they said is sent from its beginning
  (`aloud.go`, `TestAloudIsSpokenOver`). A volume turned up in the middle looks
  the same, but then nobody speaks once it has stopped, and nothing is sent
  (`TestAloudGetsLouder`). Typing, Stop and muting stop it as well
  (`TestTurnsHush`).

It isn't a model that hears by itself: a tone of voice is lost, and the words
arrive once the user pauses. A very short word said over a loudspeaker's
reading stops it and may be lost itself; over headphones it is heard
(`TestAloudAWord`).

The user's masking covers the pictures too, which it can't in ChatGPT's
session: see [Another model's session](gateway-routing.md#another-models-session).
The page says which of the two holds.

It is slower than ChatGPT's, which answers in under a second: each step waits
for a whole answer. The log and the call's own record say how long each step
took to see, to think and to act.

## What is remembered

What a session leaves for the next one is kept on this computer, by the
gateway ([`memory`](../../internal/skydive/memory), `skydive_memory.go`), so
that every client has it and any model can.

- **ChatGPT has its client keep it.** In each task it sends `memory.update`
  (tasks, files, and items: the user's words in the clear, its own notes
  sealed), and wants `memory.updated` for each. The next session's offer has
  `history` and `state_snapshot`, and it asks for the rest, which is gzipped
  JSON pages, with `memory.history.request`. The gateway answers all of it in
  the client's place (`TestSkydiveRemembers`); a client that sends a `history`
  of its own is left to do it (`TestSkydiveRead`).
- **It matters within a session too.** With no answer to its updates ChatGPT
  never sent `computer.stop`, in 887 commands of 29 sessions, so the picture
  went on. With one the stop comes half a second after the last command, and a
  second task knows of the first. So a session that is to leave nothing has a
  memory all the same, in the gateway's own RAM and gone with it
  (`TestSkydiveRemembersNothing`).
- **Another model** has no such messages. It is told the last ten tasks, what
  the user asked and what came of each, in words, as over and done
  (`memory.Tasks`, `TestRemembers`, `TestSkydiveByModelRemembers`).
- **Whose it is**: a file for each account (another model's: each provider or
  group) and each who asks, which is this computer, another by its address, or
  a gateway key (`skydiveWhose`, `TestSkydiveRemembersEach`). They are in
  `skydive-memory` in magpie's config folder, readable by the user alone.
- **How long**: 30 days (`Days`), and of ChatGPT's no more than `most`. What
  ChatGPT gives an end of its own goes then. Unfinished tasks are marked done as
  the next session begins, or it would take them up again unasked
  (`TestOldAndTooMuch`).
- **Masking**: the file has the user's own words, and what goes out is masked
  anew (`Mask`, `TestSkydiveRemembersMasked`). That is the `title`, `request`,
  `reason` and `text` of a task or a note (`spoken`), and only there is a
  value put back for the file: anything else ChatGPT wrote stays as it came,
  or it would go out in the clear the next time (`TestMaskedElsewhere`).
  Notes from sessions with masking off are never sent with it on, since nobody
  can mask what is sealed: the two have files of their own.
- **Two sessions at once**: the newer one's is kept from the first it leaves,
  and the older is told its own is too (`TestTwoSessions`).
- "Remember earlier sessions" on the page turns it off
  (`SkydivePrefs.NoMemory`), as does turning off Show request content. Forget
  deletes the folder, everyone's (`POST /api/skydive/forget`); a session that is
  open then brings none of it back (`TestForgotten`).
  Turned off while a session goes on, nothing more of that session is kept, and
  nothing of it once it is on again, as its updates build on each other
  (`Session.Quit`, `TestQuit`, `TestSkydiveRemembersNoMore`). ChatGPT is still
  told each is kept, or it would never be done.
- A file that can't be read costs the session its memory and nothing else, and
  isn't written over (`TestSkydiveMemoryUnreadable`, `TestTasks`).
- What the user typed is kept there too, by the window's app and for the window
  alone: ↑ brings it back, the newest first (`typed.json`, `AddTyped`;
  `TestTyped`, `TestSkydiveTypedBefore`). The last 100, of at most 64 KB
  together, for as long as the rest.
- ChatGPT can ask for a file it was given earlier
  (`memory.attachment.request`). None is kept, and it is told so.

## The account

With several ChatGPT accounts signed in, the gateway chooses one for each
session, and those on the same plan take turns
([A Skydive session's offer](gateway-routing.md#a-skydive-sessions-offer)).
The page's "ChatGPT account" names one instead (`settings.Skydive.Account`, its
login id), which the client sends as `X-Magpie-Account` (`offer`,
`TestOffer`). The row is there only with more than one account, or with one
chosen (`TestSkydiveAccountChosen`). When the one chosen can't be used, no
other is asked, and the window says to choose another.

What each account has left for Skydive shows under its Codex windows on the
Usage page, in Providers and in `magpie quota`
([An account's Skydive allowance](providers-accounts.md#skydive-allowance)).
No session is chosen or paused by it: `usagePause` below goes by the account's
Codex windows, and so does the gateway's choice.

## The user comes first

- Text is typed a character an event (`keystrokes`, `TestTypedACharacterAnEvent`):
  an app that reads its keys one by one, such as Calculator, takes the first
  character of an event and drops the rest. With an input method on, the
  plain keyboard is switched to for the typing, and the typing waits 50ms for
  the app to take it up (`typeText`, `TestTypedOnceTheKeyboardIsTaken`): typed
  at once, the first characters were lost or came twice.
- A single character is pressed on the key it is on, with the character set on
  the event (`Executor.character`, `Desktop.Press`; `TestCharacterIsItsKey`): a
  text field goes by the character and a game by the key, and one typed as text
  has the code of A whatever it is. One that no key has is typed. A tab and a
  new line are their keys, with no text on the event
  (`TestTabAndNewLineAreKeys`): from v0.1.7410 until the fix of 12-24 a
  tab asked for as a character ended magpie.
- A key is held by its name or by its character: ChatGPT's model holds 1 or W
  as `{"type":"computer.hold","character":"1"}` (`TestHeldCharacter`). Until
  12-24 that was refused as ambiguous, so it could play nothing that wants a key
  kept down. Pressing a key that is held is refused, with why
  (`TestPressedWhileHeld`): the press would end by letting it go.
- The user's own mouse or keyboard takes from the model only what it is at
  (`UserKind.takes`, `needs`; `TestUserTakesWhatTheyAreAt`). Until 12-24 any of it
  stopped everything, so a game played by keys stood still, its keys let go, at each
  nudge of the mouse.
  - Moving or scrolling takes the pointer: the command that uses it ends, its button
    is let go, and the model's keys go on, held ones too. Typing takes the keys. A
    click takes both, as it can change which window the keys go to, and so does
    anything while the model holds a modifier.
  - A click, drag or held button of the model's needs both for the same reason: the
    rest of what the user is writing would go to the window it clicked in. It is refused
    until 1.5s after their last key (`keyedRest`), in the Skydive window too, unless
    what they wrote there is sent (`TestNoPressAsTheyType`). A user who stops for
    longer than that in the middle of a sentence isn't covered.
  - What it takes is the user's until 250ms after the last of it, 500ms after a key.
    While a button of theirs is down it stays theirs however still they hold it, for
    5s at most should the let-go go unheard (`TestUserHoldsAButton`).
  - A command that needs what was taken, and was decided on by a picture from before,
    is refused, and with it all that the model said by then: the text for a field it
    couldn't click would go wherever the keyboard is. A wait goes by what was done
    before it.
  - Input in the Skydive window doesn't count (`TestComposerIsNoTakeover`).
- The Skydive window is over the other apps and left out of the model's
  picture, so the model would press its buttons unawares, the one that says yes
  to a review among them. Before the pointer gets to a point, presses or scrolls
  there, `Engine.reach` asks macOS which window a click there goes to
  (`Host.Under`, `windowNumberAtPoint`). When it is that window, note `through`
  has the app let the pointer through it (`ignoresMouseEvents`), and nothing is
  done until macOS answers with another window; after a second of that the
  command fails. The window takes the pointer again as soon as the session isn't
  at work: at the user's own input (which counts as such over the window too
  while it lets the pointer through), a stop, a review, the end, or when the
  model's pointer goes elsewhere. The app does so by itself when the engine is
  gone. A window the user chose to have in the model's picture is refused
  instead (`TestReachesUnderTheComposer`, `TestClientThrough`,
  `TestSkydiveThrough`).
- The model is told why a command wasn't done, as it goes on differently after
  each: `interrupted` for one that was there when the user stepped in
  (`user_input`, `review_cancelled`), `skipped` for one that came after it but
  was decided on by a picture from before (`stale_context`), `failed` for one
  that couldn't be done (`ResultOf`; `TestResults`). While the user is at it,
  `computer.input.nack` says so at most ten times a second: what they are at,
  since when and when last, in the seconds of `Engine.awake` that results and
  pictures use too. It says nothing of keys or places, and isn't sent while
  nothing is asked (`atHand`; `TestUserAtHand`). The gateway passes on
  unmasked only one that says exactly that (`skydivePlain`).
- Stop is the window's button, Esc twice within a second, or
  Cmd+Shift+Period. It holds from that moment: nothing decided on before it is
  done after "Keep going" (`TestStop`, `TestStopStaysAStop`). No picture is
  sent while it is stopped (`TestPausedShowsNoScreen`).
- In a password field macOS shows no key to the event tap (secure input), so
  Esc isn't heard there. Cmd+Shift+Period is a hot key for as long as that
  lasts (`watchSecure`).
- The shortcuts that lock the Mac or log out are never pressed (`denied`). Q is
  the key that types it, and the one that is Q while Cmd is held: "Dvorak –
  QWERTY ⌘" has another character there
  (`TestDeniedWhereCmdMovesTheLetters`).
- The session ends when the Mac is locked, sleeps or goes to another user
  (`Away`).
- At half of the account's fuller Codex window it is paused until the user says to
  go on (`usagePause`). What they do before the pause shows doesn't call it
  off: words wait, and the voice is paused again (`Client.pausing`,
  `TestClientPauseOnItsWay`).
- One that waits is ended: 1 minute with the window hidden, 5 with it shown,
  10 while it listens or is paused (`skydiveIdle`). The engine's process stays
  1 minute with no session.
- ChatGPT ends a session itself 60 seconds after the last picture it was sent:
  an `error` (`service_unavailable_error`), then `session.closed` with
  `server_closed`. With the voice listening pictures go on, and so does the
  session. So it happens to one that is paused, and to one that has nothing to
  do (`Client.ended`):
  - A paused one stays paused for the user, who may still go on with it.
    "Keep going", words typed or the voice begin another session, set as the
    last one was, which is told to go on (`Client.regain`,
    `TestClientPausedTooLong`). It knows what was done from what the last one
    left (Memory). Where nothing is kept it is told the task again, and that it
    was begun. The voice is muted from the start if it was
    (`TestClientPausedVoice`).
  - One at rest ends as one that waited does, with no error shown
    (`TestClientClosedAtRest`). Any other end is said as a failure.

## Displays

The model sees one display at a time (`shotOf`, `strip.go`). With "All
displays", which is what it is unless the user chose one, and more than one
there, it begins with the main one and goes to another by itself:

- A black strip of 128 pixels at the right of the picture has every display
  small, in one order, with a red line around the one shown (`thumbs`,
  `TestThumbs`; drawn by `beside` in `native_darwin.m`, `TestStripDrawn`). The
  picture is no wider for it: the screen gets the other 1152. The one shown is
  as new there as in the rest of the picture; each other one is taken once a
  second, and is grey until it was.
- The offer lists them in that order, with where each is on the desktop and
  how large 20 points of text are in its picture (`list`, `TestDisplayList`).
  A model that is given stills is told what the strip is in a sentence.
- Every picture of the video names the one shown, the one the pointer is on
  and the pointer's place, in a second SEI message after the time (`sview`,
  `TestSview`).
- A click in the strip, or a move there and a click where the pointer is,
  shows the model that display (`inStrip`, `turnTo`,
  `TestAnotherDisplayByItsSmallPicture`). The Mac's own pointer stays where it
  is, and the result has no `timestamp`, as no input was made. Anything else
  there is refused, and so is a click between them all and the bottom
  (`TestSmallPictureCommands`). A move there is forgotten once the user uses
  the mouse (`TestUserAfterAMoveOntoASmallPicture`).
- What is for the pointer or draws and was decided on before the change is
  refused as `stale_context`, one without a point too, as the pointer is
  somewhere else then (`Engine.allowed`); a key isn't, for it goes where it
  went before.
- The closer picture has the strip as well (`TestInspectWithTheStrip`).

No display chosen was the main one alone until v0.1.7336. Who had Skydive on
then is told once, in its window, when there is more than one display, and can
keep to the main one there (`tell` in `window.js`, `SkydivePrefs.KnowsAll`,
`skydive-window.test.cjs`). Turning Skydive on or choosing a display since
counts as knowing (`TestSkydiveKnowsAll`, `TestSkydiveToldOfAllDisplays`).

A display the user chose is all the model sees: no strip, and nothing says that
there are others (`TestOnlyTheDisplayChosen`).

Choosing another, or a change of the arrangement, takes the picture again
(`look`), also of one that is only in the strip (`TestAnotherOfThemMoves`);
commands are refused meanwhile, for their coordinates are of the old picture
(`TestOtherDisplay`, `TestDisplaysChange`, `TestStopWhileTheDisplayChanges`).
The Skydive window and the shadow under it are left out of the picture, and of
the small ones, unless the user shows them.

## The window looks as magpie does

It is made once and kept, so it can't go by what it was loaded with. Every
answer to its read says how magpie looks now (`skydiveJSON.Look`: theme, the
key of the accent's and contrast's stylesheet, reduced motion, language, font),
and a change in Settings ends the wait of that read (`skydiveDesk.looked`,
`TestSkydiveLooksAsSettingsSay`). `dress` in `window.js` puts it on.

- The stylesheet is `lookCSS`, as every window's. It knows the panel's colours
  by app.css's names, so `window.css` uses those and no others, with the values
  of the quick panel (`TestSkydiveWindowHasThePanelsColours`).
- On macOS 26 and later the page lies on Liquid Glass (`NSGlassEffectView`),
  before that on the frosted panel Wails has. The query's `glass=1` tells the
  page which (`skydiveOptions`, `TestSkydiveGlass`). Wails makes a page
  transparent only when built with a tag magpie isn't, so `skydiveClear` does.
- Between the glass and the words is the ground of magpie's theme, at 60%: with
  less of it white words over a white document can't be read, and with more
  there is no glass to see. It is flat, for a second see-through surface on the
  first makes both grey. Nothing on it has a colour of its own. Send is drawn
  in the words' colour, and the accent only goes round what has the keyboard.
- The glass throws a shadow of its own, into the corners of the window that are
  see-through, and macOS edges a window by what is drawn in it. So the content
  is cut a point inside the glass's corners. The page is as large as that
  content; Wails has it a point larger (`skydiveDress`, `skydiveFit`,
  `TestSkydiveWindowGround`, in a real window).
- The window has no shadow, for macOS's is a hard line round the glass. Its
  options say so too (`skydiveOptions`), or Wails would give it back each time
  the window is shown. A soft one is drawn in a window of its own under it (`skydiveShade`). See-through
  room for it in the same window wouldn't do: glass takes every click in its
  window, so those just beside the capsule would never get to the app there.
  The shade lets all of them through, and has a hole where the glass is, which
  would show it otherwise. As a child it goes where the window goes; its size
  is set in `skydiveFit`, and it is let go of when the window is made anew
  (`skydiveDrop`).
- The engine is told of the shade beside the window's own ids
  (`Config.Shades`), not among them: it is left out of the picture as they are,
  but a click on it is one on the app under it and not one in the Skydive
  window (`TestComposersShadow`).
- magpie doesn't set the app's appearance, and the glass goes by the window's:
  that is the theme of Settings, or the Mac's when it follows it
  (`TestSkydiveDark`).
- With less transparency asked of macOS the ground is solid, with more contrast
  there is also a line round it.
- An input method draws its candidates over the window typed into when the text
  system has that window's level (`kTSMDocumentWindowLevelPropertyTag`). AppKit
  gets it from the view's `windowLevel`, which `NSTextView` has and `WKWebView`
  doesn't, so they were drawn under this window and the quick panel, both at a
  menu bar extra's level. `sayInputLevel` gives every page of magpie's that
  answer before either is made (#11305, `TestSkydiveWindowGround`,
  `TestPanelJoinsFullScreenSpaces`).

It is one row with a field, and at the row's end only what can be done now:
Send for words, Stop at work, and to go on after a stop. A state of a few words
stands in the empty field, so the window doesn't grow and shrink with each. An
answer, a question and what went wrong have a line of their own, for the field
has no room for them, and can be read while the user types. The line is read
out in either case (`line` in `window.js`). Six languages have to fit the
field beside its widest row (`skydive-window.test.cjs`).

An answer is another model's last words (the label of `computer.turn.finished`).
ChatGPT's own model sends no words with a task's end, so there is none to show
for it. An answer keeps its line breaks, can be marked and copied, and takes
ten lines and a half at most: past that it scrolls, by the keyboard too, and
the half line shows that there is more. A screen less than 768 points high has
six lines and a half of it, so that six lines being typed over it fit too, at
the largest text size. No timer takes it away. It stays while the user types,
for it can end with a question, and when the session ends by itself for want of
work. It goes when the next words are sent or said, or the next task starts
(`reply` in `window.js`).

While the user speaks, rings go out from the microphone's button, the farther
and the clearer the louder they are; with less motion its ground answers
instead (`skydive-window.test.cjs`). The engine measures what it sends
(`loud.go`), at most every 80 ms and only when it changed, and the app hands
that to the page (`skydiveLoud`). It isn't part of the view, whose readers it
would wake, nor of the record (`TestLoud`, `TestClientLoud`). There are none
while another model's words are read aloud, since the microphone hears those
(`TestTurnsVoice`).

## An engine that ends or hangs

- stdin ending ends it: it lets go of what it holds and is gone within 3s
  (`childEnd`). The client kills one still there after 5s (`closeIn`).
- After a stop or an end it has 6s to say anything (`answerIn`). One that
  doesn't is killed and the session ends as `crashed`
  (`TestClientEngineHangs`).
- A key a dead process held stays down in macOS. After a crash or a kill a
  new engine gets the one order `letgo`, which lets go of every key and button
  that is down (`TestClientEngineCrashes`). macOS doesn't say who holds a key,
  so one the user holds just then comes up too.

## Diagnostics

The page's Advanced has Diagnostic file, whose Save writes a text file to the
user's downloads (`internal/gui/skydive_report.go`, readable by them alone)
for a person to read and send with a report. It has the version and the
system, how Skydive is set, and what happened when, from two records
(`internal/skydive/record`):

- the client's (`Client.Record`): what was asked of it (that something was,
  not what), the session's states and why, each command's kind, how it went
  and where its time went, and every ten seconds the pictures sent, the
  packets lost and the events that came, by type. The engine tells its lines
  as notes `fact`. They don't count as a sign that the engine is well, as its
  clock sends some;
- the gateway's (`gateway.SkydiveRecord`): which of how many accounts gave the
  session and what the others answered, how long it was open, how much went
  each way and over what, and another model's steps. Where the app uses a
  gateway in another process, that process has them, and the file lacks them.

A record is in memory, the newest 6000 lines of it, and gone when magpie
ends. What is never in one:

- a picture, or anything typed, said, heard or written, by the user or by the
  model, or read on the screen;
- a point on the screen or a key;
- the name of an account, a key, a display, an app, a model the user named, a
  file, this computer or its user;
- another server's own words. They may name an account or give back what was
  asked, so of a refusal there is the HTTP code or the event's code
  (`because`, `skydiveSaid`), and of a code that isn't one, "(not a code)"
  (`record.Word`).

What broke here is told in this app's words or macOS's, through
`record.Plain`, which takes out what is quoted, links, addresses, paths, ids,
secrets and the names of this computer and its user. A new line says what
happened with a fixed text and numbers. Anything else in it goes through
`Word` or `Plain`, and `TestRecordGivesNothingAway` is given it.

## macOS's permissions

Screen Recording and Accessibility are needed, the microphone for voice. With
the engine in magpie's binary macOS gives them to magpie, not to the engine
alone, so what magpie starts, an agent included, can use them too (#11191).
The page says so under the list. The engine's app has its own, and the page
says its name in System Settings (`live.Own`). magpie keeps what it was
allowed before that until the user presses Take it back, which has `tccutil`
forget magpie's Screen Recording and Accessibility and nothing else
(`live.GiveBack`, `TestGiveBack`): the page offers it once the engine has its
own, or while Skydive is off (`live.OldGrants`). The microphone is asked for
on the first use of voice, and the question may stand while the session goes
on (`TestMicrophoneQuestionStands`).

## Lock order

`turn`, `words`, then `life` or `sound`, then `mu`, in the engine. `life` is held over a whole start or end, so that a session connected ahead is
either taken over or ended (`TestAheadAskedAtTheEnd`). `reader` comes before
`mu` too: it is held while a reading aloud is begun or stopped, so one stopped
before it began isn't read (`TestTurnsHushFirst`). Nothing that
macOS answers is waited for under `mu`. The `Executor` posts each key, button
and move with its own `mu` held, after a look at the context, so a stop finds
either nothing posted or what to let go of (`TestLetGoAsItIsPressed`).

## Not covered

ChatGPT's task recordings, and sound the server sends. Windows and Linux have
no engine. Another model works for no client that sends a video alone: nothing
here decodes one.

## Verify

- `go test -race ./internal/skydive/... && go test -run Skydive ./internal/gui ./internal/gateway`
- With another model, a session's line in magpie's log has its steps and how
  long they took. A step that always takes 1.2s to see means something on the
  screen never keeps still.
- `skydive-page.test.cjs`, `skydive-window.test.cjs` in `internal/gui/tests`
- The native half (capture, event tap, key posting) has no test but for how the
  strip is drawn: it needs the grants and a real session. Try it on a Mac that
  may be typed on, for a model that misses its window types into the one
  behind.
