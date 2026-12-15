# Translating magpie's UI

This page is for whoever adds or changes a string the user sees. It says
where the strings live, how a language is picked, what checks them, and
the Korean glossary.

## Required config

- I18N_LIB: magpie's own dictionaries, no library. `t()` in
  `internal/gui/assets/i18n.js` looks the English string up in the
  active language's object.
- SRC_LOCALE: `en`. The English string is the key. There is no English
  file.
- SRC_FILE: the English keys of `internal/gui/assets/i18n.js` and of
  each `internal/gui/assets/plugins/<id>/i18n.js` (library, routing,
  usage, redact, sessions, otel).
- TGT_FILES: the `zh`, `zh-TW`, `ja`, `de` and `ko` objects in those
  files, and the per-language words outside them: the tray menu and
  tips (`internal/gui/traymenu.go`, `traywords.go`), the alerts
  (`quota_alert.go`, `signin_alert.go`, `mask_alert.go`,
  `turn_done.go`, `bark_text.go`, `elevated.go`, `installdir.go`,
  `webview2.go`), the gateway's key page (`internal/gateway/keypage.html`)
  and chat page (`internal/gateway/chatpage/magpie.js`), the
  Artifacts shell (`internal/artifact/shell.js`, `app.go`), and an
  agent setting's `Labels` (`internal/agent`).
- KEY_FORMAT: `{name}` placeholders and inline tags (`<b>`, `<a href>`,
  `<code>`) in the dictionaries; `%s` and `%d` in the Go maps.

## Optional config

- TERM_DOC: [Korean](#korean-ko) below.
- VALIDATE_CMD: `node --test internal/gui/tests/i18n-keys.test.cjs
  internal/gui/tests/i18n-en-no-cjk.test.cjs
  internal/gui/tests/nav-timeout.test.cjs`, then the language GUI files
  (`gui-zh-tw`, `gui-ja`, `gui-de`, `gui-ko`) in Chromium and WebKit,
  and `go test ./internal/gui ./internal/uilang`.
- ROUTING_FILES: `internal/uilang/uilang.go` (the system's language),
  `LOCALES` and `sysLocale` in the GUI, `LANG` in the key page, the chat
  page and the Artifacts shell, and `settings.Langs`.
- CHANGE_DETECTION_SCOPE: `internal/gui/assets/**/*.js`,
  `internal/gui/*.go`, `internal/gateway/keypage.html`,
  `internal/gateway/chatpage/*.js`, `internal/artifact/shell.js`,
  `internal/artifact/app.go`, `internal/agent/*.go`.
- HARDCODED_TEXT_POLICY: every string the user sees goes through `t()`
  and has every language ([code standards](code-standards.md)). Product,
  vendor and model names, commands, flags, paths, environment names,
  URLs, shortcuts and code stay as they are.

## Pipeline policy

There is no pipeline. The change that adds an English string writes its
words in every language in the same commit. The default update path is
a direct patch of the language objects.

## Korean (ko)

### Style

- Sentences use 해요체: 저장했어요, 연결할 수 없어요, 다시 시도해 주세요,
  삭제할까요?
- Buttons, menu items, tabs, titles and column heads are noun phrases
  with no sentence ending: 저장, 삭제, 복사, 다시 시도.
- A short state may end in 됨 or 중: 연결됨, 일시 중지됨, 쿨다운 중.
- A sort option, and the title of a list ranked by it, ends in 순: 인기순,
  좋아요순, 최신순, written solid after a noun and spaced after a verb
  phrase (많이 쓰는 순).
- A message after an action is a sentence: 복사했어요, 저장했어요. A
  button or badge that shows the state uses 됨: 복사됨.
- Write Korean word order, not the English one. Leave out what Korean
  leaves out: 당신, 귀하, a pronoun for the user, and 의, 에 대한, 을 통해
  or 에 의해 where plain Korean doesn't need them.
- Say what the English says. Add nothing and drop nothing.
- A tier, mode or plan name that a vendor shows in its own product stays
  as the vendor writes it: Fast, Ultrafast, Pro, Max.
- A word a Go file says beside the GUI (the alert's mask kinds, the tray
  menu's window names) is the GUI's word for the same English.

### English terms

These terms stay in English: Provider, Vendor, Hook, Webhook, Request,
Turn, Reasoning, Thinking, Effort, Skill, Pin, Panel, Relay,
Endpoint, Upstream, Decision model, Subagent, Instructions, Status line.

- Capitalize one only in a menu, title, tab, button or column head, and
  there wherever it sits: `Provider`, `이 Provider의 출석체크 시간`. In a
  sentence it is lower case: `provider를 추가하세요`.
- No English plural: `Providers` is `Provider`; `3 providers` is
  `provider 3개`. `Instructions` is the one that stays plural.
- A particle follows how the term sounds in Korean. The sound only picks
  the particle; the term is always written in English:

  | Term | Sounds like | Particles |
  | --- | --- | --- |
  | provider | 프로바이더 | 를, 가, 는, 로 |
  | vendor | 벤더 | 를, 가, 는, 로 |
  | hook | 훅 | 을, 이, 은, 으로 |
  | webhook | 웹훅 | 을, 이, 은, 으로 |
  | request | 리퀘스트 | 를, 가, 는, 로 |
  | turn | 턴 | 을, 이, 은, 으로 |
  | reasoning | 리즈닝 | 을, 이, 은, 으로 |
  | thinking | 씽킹 | 을, 이, 은, 으로 |
  | effort | 에포트 | 를, 가, 는, 로 |
  | skill | 스킬 | 을, 이, 은, 로 |
  | pin | 핀 | 을, 이, 은, 으로 |
  | panel | 패널 | 을, 이, 은, 로 |
  | relay | 릴레이 | 를, 가, 는, 로 |
  | endpoint | 엔드포인트 | 를, 가, 는, 로 |
  | upstream | 업스트림 | 을, 이, 은, 으로 |
  | decision model | 디시전 모델 | 을, 이, 은, 로 |
  | subagent | 서브에이전트 | 를, 가, 는, 로 |
  | instructions | 인스트럭션스 | 를, 가, 는, 로 |
  | status line | 스테이터스 라인 | 을, 이, 은, 으로 |

### Placeholders

Keep every `{placeholder}` and tag. A particle can't see what a
placeholder becomes, so write the sentence so none is needed right after
it (`{name} 항목을`, `{agent}에서`, `출처: {agent}`, `v{to} 버전으로`).
Use `(이)가`, `을(를)` or `(으)로` only when no other order reads
naturally.

A product or vendor name takes the particle its Korean sound needs:
GitHub가 (깃허브), Anthropic이 (앤트로픽), Google로 (구글).

A key that starts with `window: ` is the name of a usage window
(`winWord` in i18n.js). Its value is the name alone: `window: Daily` is
`일간`.

### Numbers and punctuation

- A counter follows its number with no space: 5분, 3개, 2시간.
  `{n} accounts` is `계정 {n}개`.
- Punctuation is ASCII: `. , ? ! : ( )`. Never 「」, 『』 or full-width
  marks.

### Common words

| English | Korean |
| --- | --- |
| Add | 추가 |
| Remove (from a list) | 제거 |
| Delete (for good) | 삭제 |
| Edit | 편집 |
| Rename | 이름 변경 |
| Save | 저장 |
| Cancel | 취소 |
| Close | 닫기 |
| Open | 열기 |
| Copy, Copied | 복사, 복사됨 |
| Done | 완료 |
| OK | 확인 |
| Apply | 적용 |
| Retry, Try again | 다시 시도 |
| Undo | 되돌리기 |
| Refresh | 새로 고침 |
| Show, Hide | 표시, 숨기기 |
| Turn on, Turn off | 켜기, 끄기 |
| On, Off | 켬, 끔 |
| Import, Bring in | 가져오기 |
| Export | 내보내기 |
| Install, Update | 설치, 업데이트 |
| Default | 기본값 |
| Learn more | 자세히 알아보기 |
| Loading… | 불러오는 중… |

### Terminology

| Concept | Source term | Korean | Notes | Never use |
| --- | --- | --- | --- | --- |
| A model service the user adds | provider | Provider / provider | | 공급자, 제공업체, 프로바이더 |
| The company behind it | vendor | Vendor / vendor | | 공급업체, 벤더 |
| A script an agent runs at a point | hook | Hook / hook | | 훅, 후크 |
| A paid account such as Claude Pro | subscription | 구독 | | |
| Its tier | plan | 플랜 | | 요금제 |
| How much was used | usage | 사용량 | | |
| A vendor's usage period | window | 사용량, 사용량 기간 | `5h window` 5시간 사용량, `weekly window` 주간 사용량, `an account's window` 계정의 사용량 기간. An app window is 창; the context window is 컨텍스트 윈도우. | 윈도우 (for usage) |
| An account out of rotation for a while | rest, resting | 쿨다운, 쿨다운 중 | | 휴식, 대기, 일시 중지 |
| A limit a key or vendor sets | limit | 제한 | rate limit: 속도 제한 | 한도 (it is the allowance's word) |
| A ceiling the user sets | cap | 상한 | | |
| What a vendor allows per period | allowance | 사용 한도 | `Allowances` (the Settings page): 사용 한도. Its particles are 가, 를, 는, 로. | 허용량, 사용량 (that is usage) |
| What is left (Quotas) | quota | 할당량 | | |
| Usage starting again | reset | 초기화 | | 재설정 |
| A window starting again | renew (usage) | 초기화 | | |
| A subscription renewing | renew (subscription) | 갱신 | | |
| | credits | 크레딧 | | |
| | balance | 잔액 | | |
| A vendor's daily reward | check-in | 출석체크 | | 체크인 |
| Money routing saved | savings | 절감액 | | |
| | gateway | 게이트웨이 | | |
| A key given to another person or computer | gateway key | 게이트웨이 키 | | |
| | agent | 에이전트 | | |
| | session | 세션 | | |
| | account | 계정 | | |
| | API key | API 키 | | |
| Signing in, and a saved sign-in | sign in, sign-in | 로그인 | sign out: 로그아웃 | 사인인 |
| | computer | 컴퓨터 | this computer: 이 컴퓨터 | 기기 |
| | routing | 라우팅 | | |
| | group | 그룹 | | |
| One model or account in a group | member | 멤버 | | 구성원 |
| What is used when the first fails | fallback | 대체 | `goes to a fallback`: 대체 항목으로 가요; `never a fallback`: 대체용으로 쓰지 않음 | 폴백, 대체로 (it reads as "mostly") |
| Keeping a conversation on one account | affinity | 어피니티 | The Routing row that sets it is `Stays`: 유지 | |
| | classifier | 분류기 | | |
| | decision model | Decision model / decision model | | 디시전 모델, 결정 모델 |
| Requests waiting their turn | queue | 큐 | | 대기열 |
| | relay | Relay / relay | | 릴레이, 중계 |
| | proxy | 프록시 | | |
| | endpoint | Endpoint / endpoint | | 엔드포인트 |
| | model | 모델 | | |
| | conversation | 대화 | | |
| One request and its reply | turn | Turn / turn | | 턴, 차례 |
| An API request | request | Request / request | | 요청, 리퀘스트 |
| One call in the usage history | call | 호출 | | |
| | token | 토큰 | | |
| | prompt | 프롬프트 | | |
| | cache | 캐시 | cache write: 캐시 쓰기; cache read: 캐시 읽기; cache hit: 캐시 적중 | |
| | context window | 컨텍스트 윈도우 | | 컨텍스트 창 |
| Shortening a long conversation | compaction, compact | 컴팩션 | | 압축 |
| | reasoning | Reasoning / reasoning | | 추론, 리즈닝 |
| Claude's thinking blocks | thinking | Thinking / thinking | | 사고, 생각, 씽킹 |
| A reasoning level | effort | Effort / effort | | 노력 수준, 추론 강도, 에포트 |
| | harness | 하네스 | | |
| | library | 라이브러리 | | |
| | skill | Skill / skill | | 스킬, 기술 |
| | plugin | 플러그인 | A command keeps its word: `omp plugin uninstall` | Plugin |
| | MCP server | MCP 서버 | | |
| Replacing secrets in a prompt | mask | 마스킹 | | |
| What a masked value goes to the vendor as | placeholder | 플레이스홀더 | | 자리표시자 |
| A kind of value masking finds | Secrets | 비밀 정보 | | 시크릿 |
| An S3 or AWS credential | secret access key, Secret | 비밀 액세스 키, 비밀 키 | access key: 액세스 키. Another service's own secret keeps its usual word: client secret 클라이언트 시크릿. | |
| | passphrase | 암호 문구 | | |
| Ending a token or key for good | revoke, revoked | 폐기 | A sign-in a vendor ended: 무효화 | 취소 |
| What a cost limit counts | estimated cost | 추정 비용 | 예상 is for a forecast | |
| Prompts an agent offers to start from | suggestions | 제안 | `Codex prompt suggestions`: Codex 프롬프트 제안. A recommended item (`Suggested`) is 추천. | |
| | profile | 프로필 | | |
| | share | 공유 | | |
| | sync | 동기화 | | |
| | pin | Pin / pin | unpin: pin 해제 | 고정, 핀 |
| | pause, resume | 일시 중지, 재개 | | |
| The tray or menu bar icon and menu | tray | 트레이 | | |
| The quick panel | quick panel, panel | 퀵패널 | `the panel`, `this panel` and `the tray panel` mean it too. A panel a plugin adds to a page (`Panels`) is Panel / panel. Another product's admin panel (a sub2api panel), or a box on a page, is 패널. | 패널, Panel (for the quick panel) |
| | Settings | 설정 | | |
| The Artifacts feature | Artifacts | 아티팩트 | | |
| The Settings page for OpenTelemetry | Observability | Observability | | 관측성 |
| Chart colors told apart without full color vision | colorblind | 색약 | `Colorblind mode`: 색약 모드 | 색각 이상 |
| The Plugins page's download switch | Mirrors in China | 중국 미러링 | One of its servers is a 미러: `중국 미러(npmmirror, jsDelivr)` | |
| What a server, provider or vendor sends back | answer, reply | 응답 | `{host} answered {code}`: {host} 응답: {code} | 답변 |
| What a model says back to a prompt | answer, reply | 답변 | An account, key or group member that answers a conversation or a turn gives its model's reply: `{who} answered in {ms}{tk}.`: {who}에서 답변했어요({ms}{tk}). How fast it answered, its status code or its connection is 응답. | 응답 |
| | restart | 재시작 | | 다시 시작 |
| Moving to another account or model | switch | 전환 | | |
| Checking a box | tick, untick | 선택, 선택 해제 | | 체크 |
| | access | 접근 | access token: 액세스 토큰 | |
| An agent another agent starts | subagent | Subagent / subagent | | 서브에이전트, 하위 에이전트 |
| What a model can call | tool | 툴 | tool call: 툴콜 | 도구 |
| | command | 명령 | | 명령어 |
| Standing directions an agent reads (CLAUDE.md, AGENTS.md) | instructions | Instructions / instructions | | 지침, 지시문, 지시사항 |
| What an agent keeps between conversations | memory | 메모리 | | 기억 |
| | chat | 채팅 | | |
| An agent's settings and its settings file | config | 설정 | | |
| The line under Claude Code's prompt (statusLine) | status line | Status line / status line | | 상태 표시줄, 상태줄 |
| What Anthropic bills past a plan | extra usage | 초과 사용량 | | 추가 사용량 |
| Money spent | spend, spent | 비용 | | 지출 |
| What a model or call costs per unit | price | 단가 | | 가격, 요금 |
| How fast a window's usage is going | pace | 소진 속도 | | 사용 속도, 페이스 |
| Where magpie sends a request on to | upstream | Upstream / upstream | | 업스트림, 상위 서버 |
| A list of models and what they can do | catalog | 카탈로그 | | |
| The bar at the top of a Mac's screen | menu bar | 메뉴 바 | | 메뉴 막대 |
| An address another service calls | webhook | Webhook / webhook | | 웹훅, 웹후크 |

## KEEP rules

- `magpie` is always lower case.
- Product, company, vendor and model names stay as they are (Claude
  Code, Codex, ChatGPT, Gemini CLI, OpenRouter, DeepSeek).
- Commands, flags, file names, paths, environment names, URLs, keyboard
  shortcuts and code stay as they are.
- Symbols stay where the English has them: `↗`, `…`, `›`, `·`, `→`,
  `—`, and emoji.

## Report policy

A translation change reports in its commit body: the strings added or
changed, the checks run, and anything left in English with why.
