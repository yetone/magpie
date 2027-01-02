// The viewer shell (docs/subsystems/artifacts.md, "Comments"): it frames
// the artifact's page and draws its comments over it: the comment mode a
// click on the page anchors a new thread in, the pins where threads sit,
// a thread's card, and the list of every thread. The page's runtime
// tells it where things are on the page; the shell alone reads and
// writes the threads, with its own token. Called with its config
// (ShellConfig).
(function (C) {
  "use strict";
  var frame = document.getElementById("page"), ui = document.getElementById("ui");
  var MSG = "artifact-shell";
  var DEV_CAPS = ["camera", "microphone", "geolocation", "midi", "motion", "screenshare", "speech"];
  var DEV_ALLOW = {
    camera: ["camera"],
    microphone: ["microphone"],
    geolocation: ["geolocation"],
    midi: ["midi"],
    motion: ["accelerometer", "gyroscope", "magnetometer"],
    screenshare: ["display-capture"],
    speech: ["microphone"]
  };
  // where the browser keeps the viewer's answers for this page. C.kept is its
  // id, until Sync gives the address to another page: what was allowed the one
  // that had it before isn't allowed that one.
  var KEPT = "magpie.artifact." + (C.kept || C.id);
  var DPERM = KEPT + ".dev:";
  var PGRANT = KEPT + ".paste";
  function devGrantOf(cap) { try { return localStorage.getItem(DPERM + cap) || "prompt"; } catch (e) { return "prompt"; } }
  function setDevGrant(cap, g) { try { if (g === "prompt") localStorage.removeItem(DPERM + cap); else localStorage.setItem(DPERM + cap, g); } catch (e) {} }
  function pGrantOf() { try { return localStorage.getItem(PGRANT) || "prompt"; } catch (e) { return "prompt"; } }
  function setPGrant(g) { try { if (g === "prompt") localStorage.removeItem(PGRANT); else localStorage.setItem(PGRANT, g); } catch (e) {} }
  function delegatedDevices() {
    var out = [];
    DEV_CAPS.forEach(function (c) { if (devGrantOf(c) === "granted") out.push(c); });
    return out;
  }
  var activeDelegated = [];
  function syncFrameAllow() {
    var base = ["autoplay", "clipboard-write", "fullscreen"];
    var seen = { autoplay: 1, "clipboard-write": 1, fullscreen: 1 };
    activeDelegated = delegatedDevices();
    activeDelegated.forEach(function (c) {
      (DEV_ALLOW[c] || []).forEach(function (tok) { if (!seen[tok]) { seen[tok] = 1; base.push(tok); } });
    });
    frame.setAttribute("allow", base.join("; "));
  }
  syncFrameAllow();
  frame.src = C.src + location.hash;

  // -- words ------------------------------------------------------------
  var WORDS = {
    zh: { "This computer is on another network now. The link opens again once it's back.": "这台电脑换了网络，回到原来的网络后，链接就能打开。", "Share on this network": "分享到这个网络", "Share on local network": "分享到局域网", "Local network": "局域网", "Internet": "互联网", "Stop sharing on the local network?": "停止在局域网分享？", "Stop sharing on the internet?": "停止在互联网分享？", "This computer isn't on a local network, so it can't share there.": "这台电脑没有连接局域网，不能这样分享。", "magpie runs in a container, which others on your network can't reach.": "magpie 运行在容器里，局域网里的其他电脑访问不到。", "If it doesn't open for others, allow magpie in this computer's firewall.": "别人打不开的话，请在这台电脑的防火墙里允许 magpie。", "Another program took the port, so links sent before don't open. Send this one.": "原来的端口被其他程序占用，之前发出的链接已打不开，请发送这个新链接。", "The link can't be opened right now. Check that magpie's gateway is running.": "链接现在打不开，请确认 magpie 的网关正在运行。", "Have {agent} change the page": "让 {agent} 修改页面", "{agent} is done": "{agent} 已改好", "See the change": "查看改动", "{agent} changed nothing": "{agent} 没有改动页面", "Changes": "改动", "Discard": "放弃", "Use it": "采用", "Unchanged lines: {n}": "{n} 行未改动", "Too much changed to show here.": "改动太多，无法显示。", "The page has changed since, and this no longer fits it.": "页面已经变了，这份改动不再适用。", "The page has changed. Look again.": "页面有变化，请再看一遍。", "Version {n} isn't on the link yet": "版本 {n} 还没更新到链接", "Update link": "更新链接", "Link updated": "链接已更新", "{agent} can change the page from version {version} on": "{agent} {version} 起才能修改页面", "{agent} can change the page only with Magpie's key": "{agent} 用 magpie 的密钥运行时才能修改页面", "Pick a model for {agent} in Magpie to have it change the page": "先在 magpie 里给 {agent} 选一个模型，才能修改页面", "Visitors' comments aren't given to a Claude subscription": "访客评论不会交给 Claude 订阅", "{agent} can't change the page on Windows yet": "Windows 上还不能让 {agent} 修改页面", "it asked for something other than the page's files": "它要求使用页面文件以外的内容", "it couldn't open the page's files": "它没能打开页面文件", "Other versions ({n})": "其他版本（{n}）", "Comment": "评论", "Comments": "评论", "Add comments": "添加评论", "Add a comment": "添加评论", "Reply": "回复", "Send to {agent}": "发给 {agent}", "Choose an agent": "选择 Agent", "Open": "未解决", "Resolved": "已解决", "Resolve": "解决", "Reopen": "重新打开", "Delete": "删除", "Delete?": "确定删除？", "Edit": "编辑", "Edited": "已编辑", "Attach image": "添加图片", "Remove image": "移除图片", "Mute": "静音", "Unmute": "取消静音", "Allow once": "仅此次允许", "Always allow {tool}": "始终允许 {tool}", "Close": "关闭", "Stop": "停止", "Try again": "重试", "{agent} is working…": "{agent} 正在处理…", "Waiting for {agent}…": "等待 {agent}…", "{agent} couldn't finish: {error}": "{agent} 没能完成：{error}", "It quit before answering.": "它还没回答就退出了。", "No comments yet": "还没有评论", "No resolved comments": "没有已解决的评论", "Comment on the page": "评论整个页面", "You": "你", "The whole page": "整个页面", "Couldn't post: {error}": "没能发出：{error}", "1 reply": "1 条回复", "{n} replies": "{n} 条回复", "magpie can't be reached": "连不上 magpie", "No agent can take it on this computer": "这台电脑上没有能处理它的 Agent", "Save “{name}”?": "保存「{name}」？", "Save": "保存", "Cancel": "取消", "Reading aloud": "正在朗读", "Listening": "正在听", "Let “{name}” take dictation?": "允许「{name}」听写？", "It gets the words you say, never the sound.": "它只拿到你说的文字，拿不到声音。", "Allow": "允许", "Don't allow": "不允许", "Ask": "询问", "Permissions": "权限", "Dictation": "听写", "Let “{name}” use {server}?": "允许「{name}」使用 {server}？", "the artifact “{title}”": "Artifact「{title}」", "It can read all resources of {server}.": "它能读取 {server} 的所有资源。", "It can get all prompts of {server}.": "它能获取 {server} 的所有提示词。", "resources": "资源", "prompts": "提示词", "It can run {tools} as you.": "它能以你的身份运行 {tools}。", "Let “{name}” read the files in {folder}?": "允许「{name}」读取 {folder} 里的文件？", "Files": "文件", "Let “{name}” comment as you?": "允许「{name}」以你的身份评论？", "Clipboard": "剪贴板", "Let “{name}” read your clipboard?": "允许「{name}」读取你的剪贴板？", "Camera": "摄像头", "Microphone": "麦克风", "Location": "位置信息", "MIDI": "MIDI 设备", "Motion sensors": "动作传感器", "Screen share": "屏幕共享", "Speech recognition": "语音识别", "Let “{name}” use {device}?": "允许「{name}」使用{device}？", "Network": "网络访问", "Share": "分享", "Link copied": "已复制链接", "People": "在线成员", "Install as app": "安装为应用", "Install “{name}”?": "安装「{name}」？", "It opens in its own window, always at its newest version.": "它在自己的窗口里打开，总是最新版本。", "Install": "安装", "In Safari, choose File › Add to Dock.": "在 Safari 里选择「文件 › 添加到程序坞」。", "Use the app button in the address bar.": "使用地址栏里的应用按钮。", "This browser can't install apps. Open the page in Chrome, Edge or Safari.": "这个浏览器不能安装应用。请在 Chrome、Edge 或 Safari 里打开这个页面。", "OK": "好", "Versions": "版本", "Version {n}": "版本 {n}", "Latest": "最新", "Saved from the page": "由页面保存", "More": "更多", "Theme": "外观", "System": "跟随系统", "Light": "浅色", "Dark": "深色", "Viewport": "视口宽度", "Full": "全宽", "View source": "查看源代码", "Find in page": "页面内查找", "Export HTML": "导出 HTML", "Export ZIP": "导出 ZIP", "Print": "打印", "Rename page…": "重命名页面…", "Rename": "重命名", "Duplicate": "创建副本", "Duplicated": "已创建副本", "Permissions & storage": "权限与存储", "Storage": "存储", "Database": "数据库", "Assets": "资源文件", "Clear data": "清空数据", "Clear assets": "清空资源", "Copy": "复制", "Copied": "已复制", "No matches": "无匹配", "Previous": "上一个", "Next": "下一个", "Dictate": "语音输入", "All": "全部", "Agents": "Agent", "Filter comments": "筛选评论", "Copy comment link": "复制评论链接", "Following {name}": "正在跟随 {name}", "Follow viewer {name}": "跟随 {name}", "Deleted": "已删除", "{n} docs": "{n} 条文档", "{n} files": "{n} 个文件", "Binary file ({size})": "二进制文件（{size}）", "File too large to preview ({size})": "文件过大无法预览（{size}）", "Title": "标题", "Voice call": "语音通话", "Hang up": "挂断", "Speaking": "正在说话", "Thinking": "思考中", "Desktop access": "桌面权限", "Default tier": "默认沙盒", "App tier": "应用访问", "Full tier": "完全访问", "Grant “{name}” {tier} desktop access?": "授予「{name}」{tier}桌面权限？", "Full computer access lets this artifact read/write any file and run commands on this computer.": "完全访问权限允许该 Artifact 读写本机任意文件并执行命令。", "No voice": "没有声音", "No voice: {why}": "没有声音：{why}", "OpenAI ended {model} on {date}. Add another provider, such as Gemini or DeepSeek.": "OpenAI 已于 {date} 停用 {model}。请添加另一个供应商，例如 Gemini 或 DeepSeek。", "OpenAI ended {model} on {date}. Pick another model in Settings.": "OpenAI 已于 {date} 停用 {model}。请在设置里另选一个模型。", "OpenAI ended its text-to-speech models on 2027-01-06. Add another provider that has one, such as Gemini or DeepSeek.": "OpenAI 已于 2027-01-06 停用它的文字转语音模型。请添加另一个供应商，例如 Gemini 或 DeepSeek。", "OpenAI ended its text-to-speech models on 2027-01-06. Pick another model in Settings › Models › Speech.": "OpenAI 已于 2027-01-06 停用它的文字转语音模型。请在 设置 › 模型 › 语音 中另选一个模型。", "Automatic has no text-to-speech model. Pick one in Settings › Models › Speech.": "「自动」没有可用的文字转语音模型。请在 设置 › 模型 › 语音 中选一个。", "Automatic has no speech-to-text model. Pick one in Settings › Models › Speech.": "「自动」没有可用的语音转文字模型。请在 设置 › 模型 › 语音 中选一个。", "the browser didn't play the reply": "浏览器没有播放这段回复", "Can't hear you": "听不到你", "Can't hear you: {why}": "听不到你说话：{why}", "the microphone isn't allowed": "麦克风没有权限", "no microphone was found": "没有找到麦克风", "the microphone didn't open": "麦克风打不开", "the microphone stopped": "麦克风断开了", "this browser can't use a microphone": "这个浏览器用不了麦克风", "the voice model didn't connect": "语音模型没有连上", "the voice connection ended": "语音连接断开了", "the voice model ended the call; Magpie's Usage says why": "语音模型结束了通话，原因见 magpie 的用量", "Magpie ended the call: something in it may not be sent": "magpie 断开了语音：里面有不允许发出的内容", "the voice model answered with an error": "语音模型返回了错误", "Invite comments": "邀请评论", "Anyone with the link can open this page on {host}, comment, and see each other's comments. Your own stay on this computer, except answers to visitors.": "拿到链接的人都能在 {host} 打开这个页面并评论，也能看到彼此的评论。你自己的评论只留在这台电脑上，回复访客的除外。", "Visitor": "访客", "Visitors": "访客", "The link can't be reached right now": "现在连不上这个链接", "The link takes no comments any more": "这个链接已不再接受评论", "Comments on the link can't be read right now.": "暂时读不到链接上的评论。", "Comments on the link can't be read right now. Last read {time}.": "暂时读不到链接上的评论，上次读取 {time}。", "Stop sharing?": "停止分享？", "The link stops working. The page stays on this computer.": "链接会失效，页面仍保留在这台电脑上。", "The link stops working. The page and visitors' comments stay on this computer.": "链接会失效，页面和访客的评论仍保留在这台电脑上。", "Invite and copy link": "邀请并复制链接", "Copy link": "复制链接", "Stop comments": "停止评论", "Stop sharing": "停止分享", "Inspect data trace": "检视数据溯源", "Stop inspecting trace": "退出数据溯源", "Compare versions": "对比版本差异", "Browse data": "浏览数据库", "Diff": "对比", "New document": "新建文档", "Save document": "保存文档", "No changes between these versions": "这两个版本之间没有差异", "No documents yet": "暂无文档", "Filter by path": "按路径筛选", "Document path (e.g. items/a)": "文档路径（如 items/a）", "Invalid JSON object": "JSON 对象格式无效", "Saved": "已保存" },
    "zh-TW": { "This computer is on another network now. The link opens again once it's back.": "這台電腦換了網路，回到原來的網路後，連結就能開啟。", "Share on this network": "分享到這個網路", "Share on local network": "分享到區域網", "Local network": "區域網", "Internet": "網際網路", "Stop sharing on the local network?": "停止在區域網分享？", "Stop sharing on the internet?": "停止在網際網路分享？", "This computer isn't on a local network, so it can't share there.": "這台電腦沒有連接區域網，無法這樣分享。", "magpie runs in a container, which others on your network can't reach.": "magpie 在容器裡執行，區域網裡的其他電腦連不到。", "If it doesn't open for others, allow magpie in this computer's firewall.": "別人打不開的話，請在這台電腦的防火牆裡允許 magpie。", "Another program took the port, so links sent before don't open. Send this one.": "原本的連接埠被其他程式佔用，之前傳出的連結已打不開，請傳送這個新連結。", "The link can't be opened right now. Check that magpie's gateway is running.": "連結現在打不開，請確認 magpie 的閘道正在執行。", "Have {agent} change the page": "讓 {agent} 修改頁面", "{agent} is done": "{agent} 已改好", "See the change": "檢視改動", "{agent} changed nothing": "{agent} 沒有改動頁面", "Changes": "改動", "Discard": "捨棄", "Use it": "採用", "Unchanged lines: {n}": "{n} 行未改動", "Too much changed to show here.": "改動太多，無法顯示。", "The page has changed since, and this no longer fits it.": "頁面已經變了，這份改動不再適用。", "The page has changed. Look again.": "頁面有變化，請再看一遍。", "Version {n} isn't on the link yet": "版本 {n} 還沒更新到連結", "Update link": "更新連結", "Link updated": "連結已更新", "{agent} can change the page from version {version} on": "{agent} {version} 起才能修改頁面", "{agent} can change the page only with Magpie's key": "{agent} 用 magpie 的金鑰執行時才能修改頁面", "Pick a model for {agent} in Magpie to have it change the page": "先在 magpie 裡給 {agent} 選一個模型，才能修改頁面", "Visitors' comments aren't given to a Claude subscription": "訪客留言不會交給 Claude 訂閱", "{agent} can't change the page on Windows yet": "Windows 上還不能讓 {agent} 修改頁面", "it asked for something other than the page's files": "它要求使用頁面檔案以外的內容", "it couldn't open the page's files": "它沒能開啟頁面檔案", "Other versions ({n})": "其他版本（{n}）", "Comment": "留言", "Comments": "留言", "Add comments": "新增留言", "Add a comment": "新增留言", "Reply": "回覆", "Send to {agent}": "傳給 {agent}", "Choose an agent": "選擇 Agent", "Open": "未解決", "Resolved": "已解決", "Resolve": "解決", "Reopen": "重新開啟", "Delete": "刪除", "Delete?": "確定刪除？", "Edit": "編輯", "Edited": "已編輯", "Attach image": "附加圖片", "Remove image": "移除圖片", "Mute": "靜音", "Unmute": "取消靜音", "Allow once": "僅此次允許", "Always allow {tool}": "永遠允許 {tool}", "Close": "關閉", "Stop": "停止", "Try again": "重試", "{agent} is working…": "{agent} 正在處理…", "Waiting for {agent}…": "等待 {agent}…", "{agent} couldn't finish: {error}": "{agent} 沒能完成：{error}", "It quit before answering.": "它還沒回答就結束了。", "No comments yet": "還沒有留言", "No resolved comments": "沒有已解決的留言", "Comment on the page": "留言給整個頁面", "You": "你", "The whole page": "整個頁面", "Couldn't post: {error}": "沒能送出：{error}", "1 reply": "1 則回覆", "{n} replies": "{n} 則回覆", "magpie can't be reached": "連不上 magpie", "No agent can take it on this computer": "這台電腦上沒有能處理它的 Agent", "Save “{name}”?": "儲存「{name}」？", "Save": "儲存", "Cancel": "取消", "Reading aloud": "正在朗讀", "Listening": "正在聽", "Let “{name}” take dictation?": "允許「{name}」聽寫？", "It gets the words you say, never the sound.": "它只拿到你說的文字，拿不到聲音。", "Allow": "允許", "Don't allow": "不允許", "Ask": "詢問", "Permissions": "權限", "Dictation": "聽寫", "Let “{name}” use {server}?": "允許「{name}」使用 {server}？", "the artifact “{title}”": "Artifact「{title}」", "It can read all resources of {server}.": "它能讀取 {server} 的所有資源。", "It can get all prompts of {server}.": "它能取得 {server} 的所有提示詞。", "resources": "資源", "prompts": "提示詞", "It can run {tools} as you.": "它能以你的身分執行 {tools}。", "Let “{name}” read the files in {folder}?": "允許「{name}」讀取 {folder} 裡的檔案？", "Files": "檔案", "Let “{name}” comment as you?": "允許「{name}」以你的身分留言？", "Clipboard": "剪貼簿", "Let “{name}” read your clipboard?": "允許「{name}」讀取你的剪貼簿？", "Camera": "相機", "Microphone": "麥克風", "Location": "位置資訊", "MIDI": "MIDI 裝置", "Motion sensors": "動作感測器", "Screen share": "螢幕分享", "Speech recognition": "語音辨識", "Let “{name}” use {device}?": "允許「{name}」使用{device}？", "Network": "網路存取", "Share": "分享", "Link copied": "已複製連結", "People": "線上成員", "Install as app": "安裝為應用程式", "Install “{name}”?": "安裝「{name}」？", "It opens in its own window, always at its newest version.": "它在自己的視窗裡開啟，永遠是最新版本。", "Install": "安裝", "In Safari, choose File › Add to Dock.": "在 Safari 裡選擇「檔案 › 加入 Dock」。", "Use the app button in the address bar.": "使用網址列裡的應用程式按鈕。", "This browser can't install apps. Open the page in Chrome, Edge or Safari.": "這個瀏覽器無法安裝應用程式。請在 Chrome、Edge 或 Safari 裡開啟這個頁面。", "OK": "好", "Versions": "版本", "Version {n}": "版本 {n}", "Latest": "最新", "Saved from the page": "由頁面儲存", "More": "更多", "Theme": "外觀", "System": "跟隨系統", "Light": "淺色", "Dark": "深色", "Viewport": "視窗寬度", "Full": "全寬", "View source": "檢視原始碼", "Find in page": "在頁面中尋找", "Export HTML": "匯出 HTML", "Export ZIP": "匯出 ZIP", "Print": "列印", "Rename page…": "重新命名頁面…", "Rename": "重新命名", "Duplicate": "建立副本", "Duplicated": "已建立副本", "Permissions & storage": "權限與儲存空間", "Storage": "儲存空間", "Database": "資料庫", "Assets": "資源檔案", "Clear data": "清除資料", "Clear assets": "清除資源", "Copy": "複製", "Copied": "已複製", "No matches": "無符合項目", "Previous": "上一個", "Next": "下一個", "Dictate": "語音輸入", "All": "全部", "Agents": "Agent", "Filter comments": "篩選留言", "Copy comment link": "複製留言連結", "Following {name}": "正在跟隨 {name}", "Follow viewer {name}": "跟隨 {name}", "Deleted": "已刪除", "{n} docs": "{n} 筆文件", "{n} files": "{n} 個檔案", "Binary file ({size})": "二進位檔案（{size}）", "File too large to preview ({size})": "檔案過大無法預覽（{size}）", "Title": "標題", "Voice call": "語音通話", "Hang up": "掛斷", "Speaking": "正在說話", "Thinking": "思考中", "Desktop access": "桌面權限", "Default tier": "預設沙盒", "App tier": "應用存取", "Full tier": "完全存取", "Grant “{name}” {tier} desktop access?": "授予「{name}」{tier}桌面權限？", "Full computer access lets this artifact read/write any file and run commands on this computer.": "完全存取權限允許該 Artifact 讀寫本機任意檔案並執行指令。", "No voice": "沒有聲音", "No voice: {why}": "沒有聲音：{why}", "OpenAI ended {model} on {date}. Add another provider, such as Gemini or DeepSeek.": "OpenAI 已於 {date} 停用 {model}。請新增另一個供應商，例如 Gemini 或 DeepSeek。", "OpenAI ended {model} on {date}. Pick another model in Settings.": "OpenAI 已於 {date} 停用 {model}。請在設定裡另選一個模型。", "OpenAI ended its text-to-speech models on 2027-01-06. Add another provider that has one, such as Gemini or DeepSeek.": "OpenAI 已於 2027-01-06 停用它的文字轉語音模型。請新增另一個供應商，例如 Gemini 或 DeepSeek。", "OpenAI ended its text-to-speech models on 2027-01-06. Pick another model in Settings › Models › Speech.": "OpenAI 已於 2027-01-06 停用它的文字轉語音模型。請在 設定 › 模型 › 語音 中另選一個模型。", "Automatic has no text-to-speech model. Pick one in Settings › Models › Speech.": "「自動」沒有可用的文字轉語音模型。請在 設定 › 模型 › 語音 中選一個。", "Automatic has no speech-to-text model. Pick one in Settings › Models › Speech.": "「自動」沒有可用的語音轉文字模型。請在 設定 › 模型 › 語音 中選一個。", "the browser didn't play the reply": "瀏覽器沒有播放這段回覆", "Can't hear you": "聽不到你", "Can't hear you: {why}": "聽不到你說話：{why}", "the microphone isn't allowed": "麥克風沒有權限", "no microphone was found": "找不到麥克風", "the microphone didn't open": "麥克風打不開", "the microphone stopped": "麥克風中斷了", "this browser can't use a microphone": "這個瀏覽器用不了麥克風", "the voice model didn't connect": "語音模型沒有連上", "the voice connection ended": "語音連線中斷了", "the voice model ended the call; Magpie's Usage says why": "語音模型結束了通話，原因見 magpie 的用量", "Magpie ended the call: something in it may not be sent": "magpie 中斷了語音：裡面有不允許送出的內容", "the voice model answered with an error": "語音模型傳回了錯誤", "Invite comments": "邀請留言", "Anyone with the link can open this page on {host}, comment, and see each other's comments. Your own stay on this computer, except answers to visitors.": "拿到連結的人都能在 {host} 開啟這個頁面並留言，也能看到彼此的留言。你自己的留言只留在這台電腦上，回覆訪客的除外。", "Visitor": "訪客", "Visitors": "訪客", "The link can't be reached right now": "現在連不上這個連結", "The link takes no comments any more": "這個連結已不再接受留言", "Comments on the link can't be read right now.": "暫時讀不到連結上的留言。", "Comments on the link can't be read right now. Last read {time}.": "暫時讀不到連結上的留言，上次讀取 {time}。", "Stop sharing?": "停止分享？", "The link stops working. The page stays on this computer.": "連結會失效，頁面仍保留在這台電腦上。", "The link stops working. The page and visitors' comments stay on this computer.": "連結會失效，頁面和訪客的留言仍保留在這台電腦上。", "Invite and copy link": "邀請並複製連結", "Copy link": "複製連結", "Stop comments": "停止留言", "Stop sharing": "停止分享", "Inspect data trace": "檢視資料溯源", "Stop inspecting trace": "退出資料溯源", "Compare versions": "對比版本差異", "Browse data": "瀏覽資料庫", "Diff": "對比", "New document": "新增文件", "Save document": "儲存文件", "No changes between these versions": "這兩個版本之間沒有差異", "No documents yet": "尚無文件", "Filter by path": "依路徑篩選", "Document path (e.g. items/a)": "文件路徑（如 items/a）", "Invalid JSON object": "JSON 物件格式無效", "Saved": "已儲存" },
    ja: { "This computer is on another network now. The link opens again once it's back.": "このパソコンは今、別のネットワークに接続しています。元のネットワークに戻るとリンクをまた開けます。", "Share on this network": "このネットワークで共有", "Share on local network": "ローカルネットワークで共有", "Local network": "ローカルネットワーク", "Internet": "インターネット", "Stop sharing on the local network?": "ローカルネットワークでの共有を停止しますか？", "Stop sharing on the internet?": "インターネットでの共有を停止しますか？", "This computer isn't on a local network, so it can't share there.": "このパソコンはローカルネットワークに接続していないため、共有できません。", "magpie runs in a container, which others on your network can't reach.": "magpie はコンテナ内で動いているため、ネットワーク上のほかのパソコンからは開けません。", "If it doesn't open for others, allow magpie in this computer's firewall.": "ほかの人が開けない場合は、このパソコンのファイアウォールで magpie を許可してください。", "Another program took the port, so links sent before don't open. Send this one.": "ほかのアプリがポートを使っているため、以前のリンクは開けません。このリンクを送り直してください。", "The link can't be opened right now. Check that magpie's gateway is running.": "リンクは今開けません。magpie のゲートウェイが動いているか確認してください。", "Have {agent} change the page": "{agent} にページの変更を頼む", "{agent} is done": "{agent} が完了", "See the change": "変更を見る", "{agent} changed nothing": "{agent} は何も変更しませんでした", "Changes": "変更", "Discard": "破棄", "Use it": "採用", "Unchanged lines: {n}": "変更のない行：{n}", "Too much changed to show here.": "変更が多すぎて表示できません。", "The page has changed since, and this no longer fits it.": "その後ページが変わったため、この変更は使えません。", "The page has changed. Look again.": "ページが変わりました。もう一度確認してください。", "Version {n} isn't on the link yet": "バージョン {n} はまだリンクに反映されていません", "Update link": "リンクを更新", "Link updated": "リンクを更新しました", "{agent} can change the page from version {version} on": "{agent} {version} 以降ならページの変更を頼めます", "{agent} can change the page only with Magpie's key": "{agent} が magpie のキーで動いている場合だけ、ページの変更を頼めます", "Pick a model for {agent} in Magpie to have it change the page": "ページの変更を頼むには、magpie で {agent} のモデルを選んでください", "Visitors' comments aren't given to a Claude subscription": "訪問者のコメントは Claude サブスクリプションには渡しません", "{agent} can't change the page on Windows yet": "Windows ではまだ {agent} にページの変更を頼めません", "it asked for something other than the page's files": "ページのファイル以外のものを求めました", "it couldn't open the page's files": "ページのファイルを開けませんでした", "Other versions ({n})": "他のバージョン（{n}）", "Comment": "コメント", "Comments": "コメント", "Add comments": "コメントを追加", "Add a comment": "コメントを追加", "Reply": "返信", "Send to {agent}": "{agent} に送る", "Choose an agent": "agent を選ぶ", "Open": "未解決", "Resolved": "解決済み", "Resolve": "解決", "Reopen": "再開", "Delete": "削除", "Delete?": "削除しますか？", "Edit": "編集", "Edited": "編集済み", "Attach image": "画像を添付", "Remove image": "画像を削除", "Mute": "ミュート", "Unmute": "ミュート解除", "Allow once": "今回のみ許可", "Always allow {tool}": "{tool} を常に許可", "Close": "閉じる", "Stop": "停止", "Try again": "再試行", "{agent} is working…": "{agent} が作業中…", "Waiting for {agent}…": "{agent} を待っています…", "{agent} couldn't finish: {error}": "{agent} は完了できませんでした：{error}", "It quit before answering.": "回答する前に終了しました。", "No comments yet": "コメントはまだありません", "No resolved comments": "解決済みのコメントはありません", "Comment on the page": "ページ全体にコメント", "You": "あなた", "The whole page": "ページ全体", "Couldn't post: {error}": "投稿できませんでした：{error}", "1 reply": "返信 1 件", "{n} replies": "返信 {n} 件", "magpie can't be reached": "magpie に接続できません", "No agent can take it on this computer": "このコンピュータには対応できる agent がありません", "Save “{name}”?": "「{name}」を保存しますか？", "Save": "保存", "Cancel": "キャンセル", "Reading aloud": "読み上げ中", "Listening": "聞き取り中", "Let “{name}” take dictation?": "「{name}」に音声入力を許可しますか？", "It gets the words you say, never the sound.": "渡るのは話した言葉だけで、音声は渡りません。", "Allow": "許可", "Don't allow": "許可しない", "Ask": "毎回確認", "Permissions": "権限", "Dictation": "音声入力", "Let “{name}” use {server}?": "「{name}」に {server} の使用を許可しますか？", "the artifact “{title}”": "アーティファクト「{title}」", "It can read all resources of {server}.": "{server} のすべてのリソースを読み取れます。", "It can get all prompts of {server}.": "{server} のすべてのプロンプトを取得できます。", "resources": "リソース", "prompts": "プロンプト", "It can run {tools} as you.": "あなたとして {tools} を実行できます。", "Let “{name}” read the files in {folder}?": "「{name}」に {folder} のファイルの読み取りを許可しますか？", "Files": "ファイル", "Let “{name}” comment as you?": "「{name}」にあなたとしてのコメントを許可しますか？", "Clipboard": "クリップボード", "Let “{name}” read your clipboard?": "「{name}」にクリップボードの読み取りを許可しますか？", "Camera": "カメラ", "Microphone": "マイク", "Location": "位置情報", "MIDI": "MIDI デバイス", "Motion sensors": "モーションセンサー", "Screen share": "画面共有", "Speech recognition": "音声認識", "Let “{name}” use {device}?": "「{name}」に{device}の使用を許可しますか？", "Network": "ネットワーク", "Share": "共有", "Link copied": "リンクをコピーしました", "People": "参加者", "Install as app": "アプリとしてインストール", "Install “{name}”?": "「{name}」をインストールしますか？", "It opens in its own window, always at its newest version.": "専用のウインドウで、常に最新のバージョンで開きます。", "Install": "インストール", "In Safari, choose File › Add to Dock.": "Safari で「ファイル › Dock に追加」を選んでください。", "Use the app button in the address bar.": "アドレスバーのアプリボタンを使ってください。", "This browser can't install apps. Open the page in Chrome, Edge or Safari.": "このブラウザはアプリをインストールできません。Chrome、Edge または Safari でページを開いてください。", "OK": "OK", "Versions": "バージョン", "Version {n}": "バージョン {n}", "Latest": "最新", "Saved from the page": "ページから保存", "More": "その他", "Theme": "テーマ", "System": "システム", "Light": "ライト", "Dark": "ダーク", "Viewport": "表示幅", "Full": "全幅", "View source": "ソースを表示", "Find in page": "ページ内検索", "Export HTML": "HTML を書き出す", "Export ZIP": "ZIP を書き出す", "Print": "印刷", "Rename page…": "ページ名を変更…", "Rename": "名前を変更", "Duplicate": "複製", "Duplicated": "複製しました", "Permissions & storage": "権限とストレージ", "Storage": "ストレージ", "Database": "データベース", "Assets": "アセット", "Clear data": "データを消去", "Clear assets": "アセットを消去", "Copy": "コピー", "Copied": "コピーしました", "No matches": "一致なし", "Previous": "前へ", "Next": "次へ", "Dictate": "音声入力", "All": "すべて", "Agents": "エージェント", "Filter comments": "コメントを絞り込む", "Copy comment link": "コメントのリンクをコピー", "Following {name}": "{name} をフォロー中", "Follow viewer {name}": "{name} をフォロー", "Deleted": "削除しました", "{n} docs": "{n} 件のドキュメント", "{n} files": "{n} 件のファイル", "Binary file ({size})": "バイナリファイル（{size}）", "File too large to preview ({size})": "ファイルが大きすぎてプレビューできません（{size}）", "Title": "タイトル", "Voice call": "音声通話", "Hang up": "終了", "Speaking": "発話中", "Thinking": "考え中", "Desktop access": "デスクトップ権限", "Default tier": "標準", "App tier": "アプリ", "Full tier": "フル", "Grant “{name}” {tier} desktop access?": "「{name}」に{tier}デスクトップ権限を許可しますか？", "Full computer access lets this artifact read/write any file and run commands on this computer.": "フルアクセスでは、このアーティファクトが任意のファイルを読み書きしコマンドを実行できます。", "No voice": "音声なし", "No voice: {why}": "音声なし：{why}", "OpenAI ended {model} on {date}. Add another provider, such as Gemini or DeepSeek.": "OpenAI は {date} に {model} の提供を終了しました。Gemini や DeepSeek など、別のプロバイダを追加してください。", "OpenAI ended {model} on {date}. Pick another model in Settings.": "OpenAI は {date} に {model} の提供を終了しました。設定で別のモデルを選んでください。", "OpenAI ended its text-to-speech models on 2027-01-06. Add another provider that has one, such as Gemini or DeepSeek.": "OpenAI は 2027-01-06 にテキストから音声のモデルの提供を終了しました。Gemini や DeepSeek など、別のプロバイダを追加してください。", "OpenAI ended its text-to-speech models on 2027-01-06. Pick another model in Settings › Models › Speech.": "OpenAI は 2027-01-06 にテキストから音声のモデルの提供を終了しました。設定 › モデル › 音声 で別のモデルを選んでください。", "Automatic has no text-to-speech model. Pick one in Settings › Models › Speech.": "「自動」で使える音声合成モデルがありません。設定 › モデル › 音声 で選んでください。", "Automatic has no speech-to-text model. Pick one in Settings › Models › Speech.": "「自動」で使える音声認識モデルがありません。設定 › モデル › 音声 で選んでください。", "the browser didn't play the reply": "ブラウザーが返答を再生しませんでした", "Can't hear you": "声が届いていません", "Can't hear you: {why}": "声が届いていません：{why}", "the microphone isn't allowed": "マイクが許可されていません", "no microphone was found": "マイクが見つかりません", "the microphone didn't open": "マイクを開けませんでした", "the microphone stopped": "マイクが切れました", "this browser can't use a microphone": "このブラウザーではマイクを使えません", "the voice model didn't connect": "音声モデルに接続できませんでした", "the voice connection ended": "音声の接続が切れました", "the voice model ended the call; Magpie's Usage says why": "音声モデルが通話を終えました。理由は Magpie の使用量にあります", "Magpie ended the call: something in it may not be sent": "Magpie が音声を切りました：送信できない内容がありました", "the voice model answered with an error": "音声モデルがエラーを返しました", "Invite comments": "コメントに招待", "Anyone with the link can open this page on {host}, comment, and see each other's comments. Your own stay on this computer, except answers to visitors.": "リンクを知っている人は誰でも {host} でこのページを開いてコメントでき、お互いのコメントも見られます。あなたのコメントは、訪問者への返信を除き、このパソコンにだけ残ります。", "Visitor": "訪問者", "Visitors": "訪問者", "The link can't be reached right now": "今はリンクに接続できません", "The link takes no comments any more": "このリンクはもうコメントを受け付けていません", "Comments on the link can't be read right now.": "今はリンク上のコメントを読み込めません。", "Comments on the link can't be read right now. Last read {time}.": "今はリンク上のコメントを読み込めません。前回の読み込み：{time}", "Stop sharing?": "共有を停止しますか？", "The link stops working. The page stays on this computer.": "リンクは使えなくなります。ページはこのパソコンに残ります。", "The link stops working. The page and visitors' comments stay on this computer.": "リンクは使えなくなります。ページと訪問者のコメントはこのパソコンに残ります。", "Invite and copy link": "招待してリンクをコピー", "Copy link": "リンクをコピー", "Stop comments": "コメントを停止", "Stop sharing": "共有を停止", "Inspect data trace": "データ追跡を検査", "Stop inspecting trace": "データ追跡を終了", "Compare versions": "バージョン比較", "Browse data": "データを閲覧", "Diff": "差分", "New document": "新規ドキュメント", "Save document": "ドキュメントを保存", "No changes between these versions": "これらのバージョン間に変更はありません", "No documents yet": "ドキュメントはまだありません", "Filter by path": "パスで絞り込み", "Document path (e.g. items/a)": "ドキュメントパス（例: items/a）", "Invalid JSON object": "無効な JSON オブジェクト", "Saved": "保存しました" },
    de: { "This computer is on another network now. The link opens again once it's back.": "Dieser Computer ist jetzt in einem anderen Netzwerk. Ist er zurück, öffnet sich der Link wieder.", "Share on this network": "In diesem Netzwerk teilen", "Share on local network": "Im lokalen Netzwerk teilen", "Local network": "Lokales Netzwerk", "Internet": "Internet", "Stop sharing on the local network?": "Nicht mehr im lokalen Netzwerk teilen?", "Stop sharing on the internet?": "Nicht mehr im Internet teilen?", "This computer isn't on a local network, so it can't share there.": "Dieser Computer ist in keinem lokalen Netzwerk und kann dort nichts teilen.", "magpie runs in a container, which others on your network can't reach.": "magpie läuft in einem Container, den andere im Netzwerk nicht erreichen.", "If it doesn't open for others, allow magpie in this computer's firewall.": "Falls andere sie nicht öffnen können, erlaube magpie in der Firewall dieses Computers.", "Another program took the port, so links sent before don't open. Send this one.": "Ein anderes Programm belegt den Port, frühere Links gehen nicht mehr. Sende diesen.", "The link can't be opened right now. Check that magpie's gateway is running.": "Der Link geht gerade nicht. Prüfe, ob magpies Gateway läuft.", "Have {agent} change the page": "Seite von {agent} ändern lassen", "{agent} is done": "{agent} ist fertig", "See the change": "Änderung ansehen", "{agent} changed nothing": "{agent} hat nichts geändert", "Changes": "Änderungen", "Discard": "Verwerfen", "Use it": "Übernehmen", "Unchanged lines: {n}": "Unveränderte Zeilen: {n}", "Too much changed to show here.": "Zu viele Änderungen, um sie hier zu zeigen.", "The page has changed since, and this no longer fits it.": "Die Seite hat sich seitdem geändert, die Änderung passt nicht mehr.", "The page has changed. Look again.": "Die Seite hat sich geändert. Bitte noch einmal ansehen.", "Version {n} isn't on the link yet": "Version {n} ist noch nicht am Link", "Update link": "Link aktualisieren", "Link updated": "Link aktualisiert", "{agent} can change the page from version {version} on": "{agent} kann die Seite ab Version {version} ändern", "{agent} can change the page only with Magpie's key": "{agent} kann die Seite nur mit Magpies Schlüssel ändern", "Pick a model for {agent} in Magpie to have it change the page": "Damit {agent} die Seite ändern kann, in Magpie ein Modell dafür wählen", "Visitors' comments aren't given to a Claude subscription": "Besucherkommentare gehen nicht an ein Claude-Abo", "{agent} can't change the page on Windows yet": "Unter Windows kann {agent} die Seite noch nicht ändern", "it asked for something other than the page's files": "es wollte etwas anderes als die Dateien der Seite", "it couldn't open the page's files": "es konnte die Dateien der Seite nicht öffnen", "Other versions ({n})": "Andere Versionen ({n})", "Comment": "Kommentieren", "Comments": "Kommentare", "Add comments": "Kommentare hinzufügen", "Add a comment": "Kommentar hinzufügen", "Reply": "Antworten", "Send to {agent}": "An {agent} senden", "Choose an agent": "Agent wählen", "Open": "Offen", "Resolved": "Erledigt", "Resolve": "Erledigen", "Reopen": "Wieder öffnen", "Delete": "Löschen", "Delete?": "Löschen?", "Edit": "Bearbeiten", "Edited": "Bearbeitet", "Attach image": "Bild anhängen", "Remove image": "Bild entfernen", "Mute": "Stummschalten", "Unmute": "Ton einschalten", "Allow once": "Einmal erlauben", "Always allow {tool}": "{tool} immer erlauben", "Close": "Schließen", "Stop": "Stoppen", "Try again": "Erneut versuchen", "{agent} is working…": "{agent} arbeitet…", "Waiting for {agent}…": "Wartet auf {agent}…", "{agent} couldn't finish: {error}": "{agent} wurde nicht fertig: {error}", "It quit before answering.": "Beendet, bevor eine Antwort kam.", "No comments yet": "Noch keine Kommentare", "No resolved comments": "Keine erledigten Kommentare", "Comment on the page": "Die ganze Seite kommentieren", "You": "Du", "The whole page": "Die ganze Seite", "Couldn't post: {error}": "Nicht gesendet: {error}", "1 reply": "1 Antwort", "{n} replies": "{n} Antworten", "magpie can't be reached": "magpie ist nicht erreichbar", "No agent can take it on this computer": "Kein Agent auf diesem Computer kann es übernehmen", "Save “{name}”?": "„{name}“ sichern?", "Save": "Sichern", "Cancel": "Abbrechen", "Reading aloud": "Wird vorgelesen", "Listening": "Hört zu", "Let “{name}” take dictation?": "„{name}“ Diktieren erlauben?", "It gets the words you say, never the sound.": "Die Seite bekommt nur deine Wörter, nie den Ton.", "Allow": "Erlauben", "Don't allow": "Nicht erlauben", "Ask": "Fragen", "Permissions": "Berechtigungen", "Dictation": "Diktieren", "Let “{name}” use {server}?": "„{name}“ {server} verwenden lassen?", "the artifact “{title}”": "das Artifact „{title}“", "It can read all resources of {server}.": "Die Seite kann alle Ressourcen von {server} lesen.", "It can get all prompts of {server}.": "Die Seite kann alle Prompts von {server} abrufen.", "resources": "Ressourcen", "prompts": "Prompts", "It can run {tools} as you.": "Die Seite kann {tools} in deinem Namen ausführen.", "Let “{name}” read the files in {folder}?": "„{name}“ die Dateien in {folder} lesen lassen?", "Files": "Dateien", "Let “{name}” comment as you?": "„{name}“ in deinem Namen kommentieren lassen?", "Clipboard": "Zwischenablage", "Let “{name}” read your clipboard?": "„{name}“ deine Zwischenablage lesen lassen?", "Camera": "Kamera", "Microphone": "Mikrofon", "Location": "Standort", "MIDI": "MIDI-Geräte", "Motion sensors": "Bewegungssensoren", "Screen share": "Bildschirmfreigabe", "Speech recognition": "Spracherkennung", "Let “{name}” use {device}?": "„{name}“ Zugriff auf {device} erlauben?", "Network": "Netzwerk", "Share": "Teilen", "Link copied": "Link kopiert", "People": "Personen", "Install as app": "Als App installieren", "Install “{name}”?": "„{name}“ installieren?", "It opens in its own window, always at its newest version.": "Sie öffnet sich in einem eigenen Fenster, immer in der neuesten Version.", "Install": "Installieren", "In Safari, choose File › Add to Dock.": "Wähle in Safari „Ablage › Zum Dock hinzufügen“.", "Use the app button in the address bar.": "Nutze die App-Taste in der Adressleiste.", "This browser can't install apps. Open the page in Chrome, Edge or Safari.": "Dieser Browser kann keine Apps installieren. Öffne die Seite in Chrome, Edge oder Safari.", "OK": "OK", "Versions": "Versionen", "Version {n}": "Version {n}", "Latest": "Aktuell", "Saved from the page": "Von der Seite gespeichert", "More": "Mehr", "Theme": "Design", "System": "System", "Light": "Hell", "Dark": "Dunkel", "Viewport": "Ansichtsbreite", "Full": "Voll", "View source": "Quellcode anzeigen", "Find in page": "Auf Seite suchen", "Export HTML": "HTML exportieren", "Export ZIP": "ZIP exportieren", "Print": "Drucken", "Rename page…": "Seite umbenennen…", "Rename": "Umbenennen", "Duplicate": "Duplizieren", "Duplicated": "Dupliziert", "Permissions & storage": "Berechtigungen & Speicher", "Storage": "Speicher", "Database": "Datenbank", "Assets": "Dateien", "Clear data": "Daten löschen", "Clear assets": "Dateien löschen", "Copy": "Kopieren", "Copied": "Kopiert", "No matches": "Keine Treffer", "Previous": "Zurück", "Next": "Weiter", "Dictate": "Diktieren", "All": "Alle", "Agents": "Agents", "Filter comments": "Kommentare filtern", "Copy comment link": "Kommentarlink kopieren", "Following {name}": "Folgt {name}", "Follow viewer {name}": "{name} folgen", "Deleted": "Gelöscht", "{n} docs": "{n} Dokumente", "{n} files": "{n} Dateien", "Binary file ({size})": "Binärdatei ({size})", "File too large to preview ({size})": "Datei zu groß für Vorschau ({size})", "Title": "Titel", "Voice call": "Sprachanruf", "Hang up": "Auflegen", "Speaking": "Spricht", "Thinking": "Denkt nach", "Desktop access": "Desktop-Zugriff", "Default tier": "Standard", "App tier": "App", "Full tier": "Voll", "Grant “{name}” {tier} desktop access?": "„{name}“ {tier}-Desktop-Zugriff gewähren?", "Full computer access lets this artifact read/write any file and run commands on this computer.": "Vollzugriff erlaubt diesem Artifact, beliebige Dateien zu lesen/schreiben und Befehle auszuführen.", "No voice": "Kein Ton", "No voice: {why}": "Kein Ton: {why}", "OpenAI ended {model} on {date}. Add another provider, such as Gemini or DeepSeek.": "OpenAI hat {model} am {date} eingestellt. Füge einen anderen Anbieter hinzu, z. B. Gemini oder DeepSeek.", "OpenAI ended {model} on {date}. Pick another model in Settings.": "OpenAI hat {model} am {date} eingestellt. Wähle in den Einstellungen ein anderes Modell.", "OpenAI ended its text-to-speech models on 2027-01-06. Add another provider that has one, such as Gemini or DeepSeek.": "OpenAI hat seine Modelle für Text zu Sprache am 2027-01-06 eingestellt. Füge einen anderen Anbieter hinzu, z. B. Gemini oder DeepSeek.", "OpenAI ended its text-to-speech models on 2027-01-06. Pick another model in Settings › Models › Speech.": "OpenAI hat seine Modelle für Text zu Sprache am 2027-01-06 eingestellt. Wähle unter Einstellungen › Modelle › Sprache ein anderes Modell.", "Automatic has no text-to-speech model. Pick one in Settings › Models › Speech.": "Automatisch hat kein Sprachausgabemodell. Wähle eines unter Einstellungen › Modelle › Sprache.", "Automatic has no speech-to-text model. Pick one in Settings › Models › Speech.": "Automatisch hat kein Spracherkennungsmodell. Wähle eines unter Einstellungen › Modelle › Sprache.", "the browser didn't play the reply": "Der Browser hat die Antwort nicht abgespielt", "Can't hear you": "Nicht zu hören", "Can't hear you: {why}": "Nicht zu hören: {why}", "the microphone isn't allowed": "Das Mikrofon ist nicht erlaubt", "no microphone was found": "Es wurde kein Mikrofon gefunden", "the microphone didn't open": "Das Mikrofon ließ sich nicht öffnen", "the microphone stopped": "Das Mikrofon wurde getrennt", "this browser can't use a microphone": "Dieser Browser kann kein Mikrofon nutzen", "the voice model didn't connect": "Das Sprachmodell hat sich nicht verbunden", "the voice connection ended": "Die Sprachverbindung ist beendet", "the voice model ended the call; Magpie's Usage says why": "Das Sprachmodell hat den Anruf beendet; den Grund zeigt Magpie unter Nutzung", "Magpie ended the call: something in it may not be sent": "Magpie hat die Sprachverbindung beendet: etwas darin darf nicht gesendet werden", "the voice model answered with an error": "Das Sprachmodell hat mit einem Fehler geantwortet", "Invite comments": "Zum Kommentieren einladen", "Anyone with the link can open this page on {host}, comment, and see each other's comments. Your own stay on this computer, except answers to visitors.": "Wer den Link hat, kann diese Seite auf {host} öffnen, kommentieren und die Kommentare der anderen sehen. Deine eigenen bleiben auf diesem Computer, außer Antworten an Besucher.", "Visitor": "Besucher", "Visitors": "Besucher", "The link can't be reached right now": "Der Link ist gerade nicht erreichbar", "The link takes no comments any more": "Der Link nimmt keine Kommentare mehr an", "Comments on the link can't be read right now.": "Die Kommentare am Link lassen sich gerade nicht laden.", "Comments on the link can't be read right now. Last read {time}.": "Die Kommentare am Link lassen sich gerade nicht laden. Zuletzt geladen: {time}", "Stop sharing?": "Nicht mehr teilen?", "The link stops working. The page stays on this computer.": "Der Link funktioniert dann nicht mehr. Die Seite bleibt auf diesem Computer.", "The link stops working. The page and visitors' comments stay on this computer.": "Der Link funktioniert dann nicht mehr. Die Seite und die Kommentare der Besucher bleiben auf diesem Computer.", "Invite and copy link": "Einladen und Link kopieren", "Copy link": "Link kopieren", "Stop comments": "Kommentare beenden", "Stop sharing": "Teilen beenden", "Inspect data trace": "Daten-Trace prüfen", "Stop inspecting trace": "Trace-Prüfung beenden", "Compare versions": "Versionen vergleichen", "Browse data": "Daten durchsuchen", "Diff": "Diff", "New document": "Neues Dokument", "Save document": "Dokument speichern", "No changes between these versions": "Keine Änderungen zwischen diesen Versionen", "No documents yet": "Noch keine Dokumente", "Filter by path": "Nach Pfad filtern", "Document path (e.g. items/a)": "Dokumentpfad (z. B. items/a)", "Invalid JSON object": "Ungültiges JSON-Objekt", "Saved": "Gespeichert" },
    ko: { "This computer is on another network now. The link opens again once it's back.": "이 컴퓨터가 지금 다른 네트워크에 연결되어 있습니다. 원래 네트워크로 돌아오면 링크가 다시 열립니다.", "Share on this network": "이 네트워크에 공유", "Share on local network": "로컬 네트워크에 공유", "Local network": "로컬 네트워크", "Internet": "인터넷", "Stop sharing on the local network?": "로컬 네트워크 공유를 중지할까요?", "Stop sharing on the internet?": "인터넷 공유를 중지할까요?", "This computer isn't on a local network, so it can't share there.": "이 컴퓨터가 로컬 네트워크에 연결되어 있지 않아 공유할 수 없습니다.", "magpie runs in a container, which others on your network can't reach.": "magpie가 컨테이너에서 실행 중이라 네트워크의 다른 컴퓨터에서 접속할 수 없습니다.", "If it doesn't open for others, allow magpie in this computer's firewall.": "다른 사람이 열 수 없으면 이 컴퓨터의 방화벽에서 magpie를 허용하세요.", "Another program took the port, so links sent before don't open. Send this one.": "다른 프로그램이 포트를 사용해 이전에 보낸 링크는 열리지 않습니다. 이 링크를 보내세요.", "The link can't be opened right now. Check that magpie's gateway is running.": "지금은 링크를 열 수 없습니다. magpie 게이트웨이가 실행 중인지 확인하세요.", "Have {agent} change the page": "{agent}에게 페이지 수정 맡기기", "{agent} is done": "{agent} 수정 완료", "See the change": "변경 내용 보기", "{agent} changed nothing": "{agent}가 바꾼 내용이 없어요", "Changes": "변경 내용", "Discard": "버리기", "Use it": "적용", "Unchanged lines: {n}": "변경 없는 줄: {n}", "Too much changed to show here.": "변경 내용이 너무 많아 표시할 수 없어요.", "The page has changed since, and this no longer fits it.": "그 사이 페이지가 바뀌어 이 변경은 적용할 수 없어요.", "The page has changed. Look again.": "페이지가 바뀌었어요. 다시 확인해 주세요.", "Version {n} isn't on the link yet": "버전 {n}은 아직 링크에 반영되지 않았어요", "Update link": "링크 업데이트", "Link updated": "링크를 업데이트했어요", "{agent} can change the page from version {version} on": "{agent} {version}부터 페이지 수정을 맡길 수 있어요", "{agent} can change the page only with Magpie's key": "{agent}가 magpie 키로 실행될 때만 페이지 수정을 맡길 수 있어요", "Pick a model for {agent} in Magpie to have it change the page": "페이지 수정을 맡기려면 magpie에서 {agent}의 모델을 선택하세요", "Visitors' comments aren't given to a Claude subscription": "방문자 댓글은 Claude 구독에 넘기지 않아요", "{agent} can't change the page on Windows yet": "Windows에서는 아직 {agent}에게 페이지 수정을 맡길 수 없어요", "it asked for something other than the page's files": "페이지 파일이 아닌 것을 요청했어요", "it couldn't open the page's files": "페이지 파일을 열지 못했어요", "Other versions ({n})": "다른 버전({n})", "Comment": "댓글 달기", "Comments": "댓글", "Add comments": "댓글 추가", "Add a comment": "댓글 추가", "Reply": "답글", "Send to {agent}": "{agent}에 보내기", "Choose an agent": "에이전트 선택", "Open": "미해결", "Resolved": "해결됨", "Resolve": "해결", "Reopen": "다시 열기", "Delete": "삭제", "Delete?": "삭제할까요?", "Edit": "편집", "Edited": "편집됨", "Attach image": "이미지 첨부", "Remove image": "이미지 제거", "Mute": "음소거", "Unmute": "음소거 해제", "Allow once": "이번만 허용", "Always allow {tool}": "{tool} 항상 허용", "Close": "닫기", "Stop": "중지", "Try again": "다시 시도", "{agent} is working…": "{agent} 작업 중…", "Waiting for {agent}…": "{agent} 기다리는 중…", "{agent} couldn't finish: {error}": "{agent} 작업을 끝내지 못했어요: {error}", "It quit before answering.": "답변하기 전에 종료됐어요.", "No comments yet": "아직 댓글이 없어요", "No resolved comments": "해결된 댓글이 없어요", "Comment on the page": "페이지 전체에 댓글 달기", "You": "나", "The whole page": "페이지 전체", "Couldn't post: {error}": "올리지 못했어요: {error}", "1 reply": "답글 1개", "{n} replies": "답글 {n}개", "magpie can't be reached": "magpie에 연결할 수 없어요", "No agent can take it on this computer": "이 컴퓨터에는 이 일을 맡을 에이전트가 없어요", "Save “{name}”?": "“{name}” 파일을 저장할까요?", "Save": "저장", "Cancel": "취소", "Reading aloud": "소리 내어 읽는 중", "Listening": "듣는 중", "Let “{name}” take dictation?": "“{name}”에 받아쓰기를 허용할까요?", "It gets the words you say, never the sound.": "말한 내용만 전달되고 소리는 전달되지 않아요.", "Allow": "허용", "Don't allow": "허용 안 함", "Ask": "매번 묻기", "Permissions": "권한", "Dictation": "받아쓰기", "Let “{name}” use {server}?": "“{name}”에 {server} 사용을 허용할까요?", "the artifact “{title}”": "아티팩트 “{title}”", "It can read all resources of {server}.": "{server}의 모든 리소스를 읽을 수 있어요.", "It can get all prompts of {server}.": "{server}의 모든 프롬프트를 가져올 수 있어요.", "resources": "리소스", "prompts": "프롬프트", "It can run {tools} as you.": "내 권한으로 {tools} 툴을 실행할 수 있어요.", "Let “{name}” read the files in {folder}?": "“{name}”에 {folder} 폴더의 파일 읽기를 허용할까요?", "Files": "파일", "Let “{name}” comment as you?": "“{name}”에 내 이름으로 댓글 달기를 허용할까요?", "Clipboard": "클립보드", "Let “{name}” read your clipboard?": "“{name}”에 클립보드 읽기를 허용할까요?", "Camera": "카메라", "Microphone": "마이크", "Location": "위치 정보", "MIDI": "MIDI 장치", "Motion sensors": "동작 센서", "Screen share": "화면 공유", "Speech recognition": "음성 인식", "Let “{name}” use {device}?": "“{name}”에 {device} 사용을 허용할까요?", "Network": "네트워크", "Share": "공유", "Link copied": "링크 복사됨", "People": "참여자", "Install as app": "앱으로 설치", "Install “{name}”?": "“{name}” 앱을 설치할까요?", "It opens in its own window, always at its newest version.": "전용 창에서 항상 최신 버전으로 열려요.", "Install": "설치", "In Safari, choose File › Add to Dock.": "Safari에서 파일 › Dock에 추가를 선택해 주세요.", "Use the app button in the address bar.": "주소창의 앱 버튼을 사용해 주세요.", "This browser can't install apps. Open the page in Chrome, Edge or Safari.": "이 브라우저에서는 앱을 설치할 수 없어요. Chrome, Edge 또는 Safari에서 페이지를 열어 주세요.", "OK": "확인", "Versions": "버전", "Version {n}": "버전 {n}", "Latest": "최신", "Saved from the page": "페이지에서 저장함", "More": "더 보기", "Theme": "테마", "System": "시스템", "Light": "라이트", "Dark": "다크", "Viewport": "화면 너비", "Full": "전체", "View source": "소스 보기", "Find in page": "페이지에서 찾기", "Export HTML": "HTML 내보내기", "Export ZIP": "ZIP 내보내기", "Print": "인쇄", "Rename page…": "페이지 이름 바꾸기…", "Rename": "이름 바꾸기", "Duplicate": "복제", "Duplicated": "복제됨", "Permissions & storage": "권한 및 저장소", "Storage": "저장소", "Database": "데이터베이스", "Assets": "에셋", "Clear data": "데이터 지우기", "Clear assets": "에셋 지우기", "Copy": "복사", "Copied": "복사됨", "No matches": "결과 없음", "Previous": "이전", "Next": "다음", "Dictate": "음성 입력", "All": "전체", "Agents": "에이전트", "Filter comments": "댓글 필터", "Copy comment link": "댓글 링크 복사", "Following {name}": "{name} 팔로우 중", "Follow viewer {name}": "{name} 팔로우", "Deleted": "삭제됨", "{n} docs": "문서 {n}개", "{n} files": "파일 {n}개", "Binary file ({size})": "바이너리 파일 ({size})", "File too large to preview ({size})": "미리보기에는 파일이 너무 커요 ({size})", "Title": "제목", "Voice call": "음성 통화", "Hang up": "끊기", "Speaking": "말하는 중", "Thinking": "생각 중", "Desktop access": "데스크톱 권한", "Default tier": "기본", "App tier": "앱", "Full tier": "전체", "Grant “{name}” {tier} desktop access?": "“{name}”에 {tier} 데스크톱 권한을 허용할까요?", "Full computer access lets this artifact read/write any file and run commands on this computer.": "전체 접근 권한은 이 아티팩트가 모든 파일을 읽고 쓰며 명령을 실행할 수 있게 해요.", "No voice": "소리 없음", "No voice: {why}": "소리 없음: {why}", "OpenAI ended {model} on {date}. Add another provider, such as Gemini or DeepSeek.": "OpenAI가 {date}에 {model} 제공을 종료했어요. Gemini나 DeepSeek 같은 다른 provider를 추가하세요.", "OpenAI ended {model} on {date}. Pick another model in Settings.": "OpenAI가 {date}에 {model} 제공을 종료했어요. 설정에서 다른 모델을 고르세요.", "OpenAI ended its text-to-speech models on 2027-01-06. Add another provider that has one, such as Gemini or DeepSeek.": "OpenAI가 2027-01-06에 텍스트 음성 변환 모델 제공을 종료했어요. Gemini나 DeepSeek 같은 다른 provider를 추가하세요.", "OpenAI ended its text-to-speech models on 2027-01-06. Pick another model in Settings › Models › Speech.": "OpenAI가 2027-01-06에 텍스트 음성 변환 모델 제공을 종료했어요. 설정 › 모델 › 음성에서 다른 모델을 고르세요.", "Automatic has no text-to-speech model. Pick one in Settings › Models › Speech.": "자동으로 쓸 텍스트 음성 변환 모델이 없어요. 설정 › 모델 › 음성에서 하나를 고르세요.", "Automatic has no speech-to-text model. Pick one in Settings › Models › Speech.": "자동으로 쓸 음성 텍스트 변환 모델이 없어요. 설정 › 모델 › 음성에서 하나를 고르세요.", "the browser didn't play the reply": "브라우저가 답변을 재생하지 않았어요", "Can't hear you": "목소리가 안 들려요", "Can't hear you: {why}": "목소리가 안 들려요: {why}", "the microphone isn't allowed": "마이크 권한이 없어요", "no microphone was found": "마이크를 찾을 수 없어요", "the microphone didn't open": "마이크를 열지 못했어요", "the microphone stopped": "마이크 연결이 끊겼어요", "this browser can't use a microphone": "이 브라우저에서는 마이크를 쓸 수 없어요", "the voice model didn't connect": "음성 모델에 연결하지 못했어요", "the voice connection ended": "음성 연결이 끊겼어요", "the voice model ended the call; Magpie's Usage says why": "음성 모델이 통화를 끝냈어요. 이유는 Magpie의 사용량에 있어요", "Magpie ended the call: something in it may not be sent": "Magpie가 음성을 끊었어요: 보낼 수 없는 내용이 있었어요", "the voice model answered with an error": "음성 모델이 오류로 답했어요", "Invite comments": "댓글 초대", "Anyone with the link can open this page on {host}, comment, and see each other's comments. Your own stay on this computer, except answers to visitors.": "링크가 있으면 누구나 {host}에서 이 페이지를 열고 댓글을 달고 서로의 댓글을 볼 수 있어요. 내 댓글은 방문자에게 단 답글을 빼고 이 컴퓨터에만 남아요.", "Visitor": "방문자", "Visitors": "방문자", "The link can't be reached right now": "지금은 링크에 연결할 수 없어요", "The link takes no comments any more": "이 링크는 더 이상 댓글을 받지 않아요", "Comments on the link can't be read right now.": "지금은 링크의 댓글을 불러올 수 없어요.", "Comments on the link can't be read right now. Last read {time}.": "지금은 링크의 댓글을 불러올 수 없어요. 마지막으로 불러온 시각: {time}", "Stop sharing?": "공유를 중지할까요?", "The link stops working. The page stays on this computer.": "링크는 더 이상 열리지 않습니다. 페이지는 이 컴퓨터에 남습니다.", "The link stops working. The page and visitors' comments stay on this computer.": "링크는 더 이상 열리지 않습니다. 페이지와 방문자의 댓글은 이 컴퓨터에 남습니다.", "Invite and copy link": "초대하고 링크 복사", "Copy link": "링크 복사", "Stop comments": "댓글 중지", "Stop sharing": "공유 중지", "Inspect data trace": "데이터 추적 검사", "Stop inspecting trace": "데이터 추적 종료", "Compare versions": "버전 비교", "Browse data": "데이터 보기", "Diff": "비교", "New document": "새 문서", "Save document": "문서 저장", "No changes between these versions": "두 버전 사이에 변경 사항이 없습니다", "No documents yet": "아직 문서가 없습니다", "Filter by path": "경로로 필터링", "Document path (e.g. items/a)": "문서 경로(예: items/a)", "Invalid JSON object": "올바른 JSON 객체가 아닙니다", "Saved": "저장됨" }
  };
  var TAGS = { en: "en", zh: "zh-CN", "zh-TW": "zh-TW", ja: "ja-JP", de: "de-DE", ko: "ko-KR" };
  function sysLang(s) {
    s = (s || "").toLowerCase();
    if (/^zh-(tw|hk|mo|hant)\b/.test(s)) return "zh-TW";
    return /^(zh|ja|de|ko)/.test(s) ? s.slice(0, 2) : "en";
  }
  var lang = C.lang && C.lang !== "system" && TAGS[C.lang] ? C.lang : sysLang(navigator.language);
  document.documentElement.lang = TAGS[lang];
  function t(s, vars) {
    var w = (WORDS[lang] && WORDS[lang][s]) || s;
    return vars ? w.replace(/\{(\w+)\}/g, function (m, k) { return k in vars ? String(vars[k]) : m; }) : w;
  }
  var rtf = window.Intl && Intl.RelativeTimeFormat ? new Intl.RelativeTimeFormat(TAGS[lang], { numeric: "auto", style: "short" }) : null;
  function ago(iso) {
    var s = (Date.now() - Date.parse(iso)) / 1000;
    if (!rtf || !isFinite(s)) return "";
    if (s < 45) return rtf.format(0, "second");
    if (s < 3600) return rtf.format(-Math.round(s / 60), "minute");
    if (s < 86400) return rtf.format(-Math.round(s / 3600), "hour");
    if (s < 86400 * 30) return rtf.format(-Math.round(s / 86400), "day");
    return new Date(iso).toLocaleDateString(TAGS[lang]);
  }

  // clock is a moment as itself, not as how long ago: what says it may
  // stand for hours
  function clock(iso) {
    var d = new Date(iso), at = { hour: "numeric", minute: "2-digit" };
    if (d.toDateString() !== new Date().toDateString()) { at.month = "short"; at.day = "numeric"; }
    return d.toLocaleString(TAGS[lang], at);
  }

  // -- DOM --------------------------------------------------------------
  function el(tag, cls, kids) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    (kids || []).forEach(function (k) { if (k != null) e.appendChild(typeof k === "string" ? document.createTextNode(k) : k); });
    return e;
  }
  var SVG = {
    comment: '<path d="M4 5.5A2.5 2.5 0 0 1 6.5 3h11A2.5 2.5 0 0 1 20 5.5v8a2.5 2.5 0 0 1-2.5 2.5H10l-4.2 3.6c-.5.4-1.3.1-1.3-.6V16A2.5 2.5 0 0 1 4 13.5z" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"/><path d="M12 6.5v6M9 9.5h6" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"/>',
    list: '<path d="M4 6h16M4 12h16M4 18h10" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"/>',
    check: '<path d="m5 12.5 4.5 4.5L19 7.5" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/>',
    reopen: '<path d="M5 12a7 7 0 1 0 2.1-5" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"/><path d="M6.5 3.5v4h4" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>',
    trash: '<path d="M5 7h14M10 7V5h4v2M7 7l1 12h8l1-12" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>',
    close: '<path d="m7 7 10 10M17 7 7 17" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/>',
    edit: '<path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L8 18l-4 1 1-4z" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>',
    image: '<rect x="3.5" y="4.5" width="17" height="15" rx="2.5" fill="none" stroke="currentColor" stroke-width="1.7"/><circle cx="9" cy="10" r="1.5" fill="currentColor"/><path d="m4.5 17 5-5 4 4 2.5-2.5 3.5 3.5" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/>',
    soundOn: '<path d="M4.5 9.5h3.5l4.5-3.8v12.6L8 14.5H4.5z" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"/><path d="M15.5 9.2a4 4 0 0 1 0 5.6M18 6.8a7.4 7.4 0 0 1 0 10.4" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"/>',
    soundOff: '<path d="M4.5 9.5h3.5l4.5-3.8v12.6L8 14.5H4.5z" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"/><path d="m16 9.5 4.5 5M20.5 9.5 16 14.5" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"/>',
    chevron: '<path d="m7 10 5 5 5-5" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>',
    install: '<rect x="4" y="4" width="16" height="16" rx="4.5" fill="none" stroke="currentColor" stroke-width="1.7"/><path d="M12 8v7.5M8.75 12.25 12 15.5l3.25-3.25" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>',
    more: '<circle cx="6" cy="12" r="1.6" fill="currentColor"/><circle cx="12" cy="12" r="1.6" fill="currentColor"/><circle cx="18" cy="12" r="1.6" fill="currentColor"/>',
    code: '<path d="m8.5 8-4 4 4 4M15.5 8l4 4-4 4M13.5 6l-3 12" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>',
    search: '<circle cx="11" cy="11" r="6" fill="none" stroke="currentColor" stroke-width="1.7"/><path d="m15.8 15.8 4 4" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/>',
    download: '<path d="M12 4.5v10.5M8 11.5l4 4 4-4M5 19h14" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>',
    print: '<path d="M7 8V4.5h10V8M7 15.5H5.5A2 2 0 0 1 3.5 13.5v-3a2 2 0 0 1 2-2h13a2 2 0 0 1 2 2v3a2 2 0 0 1-2 2H17M7 13.5h10v6H7z" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round"/>',
    copy: '<rect x="8.5" y="8.5" width="11" height="11" rx="2" fill="none" stroke="currentColor" stroke-width="1.7"/><path d="M5.5 15.5h-.5a2 2 0 0 1-2-2v-8a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2v.5" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"/>',
    mic: '<rect x="9" y="3.5" width="6" height="10" rx="3" fill="none" stroke="currentColor" stroke-width="1.7"/><path d="M5.5 11a6.5 6.5 0 0 0 13 0M12 17.5v3" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"/>',
    link: '<path d="M10 14l4-4M8.5 10.5l-2 2a3 3 0 0 0 4.2 4.2l2-2M15.5 13.5l2-2a3 3 0 0 0-4.2-4.2l-2 2" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"/>',
    commentOff: '<path d="M8.4 3h9.1A2.5 2.5 0 0 1 20 5.5v8c0 .6-.2 1.2-.6 1.6M16 16h-6l-4.2 3.6c-.5.4-1.3.1-1.3-.6V16A2.5 2.5 0 0 1 4 13.5v-8c0-.6.2-1.1.5-1.5M4 3l16 16" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>',
    lan: '<path d="M9.2 3.5h5.6v5H9.2zM3.5 15.5h5.6v5H3.5zM14.9 15.5h5.6v5h-5.6zM12 8.5V12M6.3 15.5V12h11.4v3.5" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round" stroke-linecap="round"/>',
    linkOff: '<path d="M8.5 10.5l-2 2a3 3 0 0 0 4.2 4.2l2-2M15.5 13.5l2-2a3 3 0 0 0-4.2-4.2l-2 2M5 5l14 14" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"/>',
    invite: '<circle cx="10" cy="8" r="3.5" fill="none" stroke="currentColor" stroke-width="1.7"/><path d="M3.5 19.5c.4-3.6 3-5.5 6.5-5.5 1.6 0 3 .4 4.1 1.2M18 13.5v6M15 16.5h6" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"/>',
    shield: '<path d="M12 3.5 5 6.5v5.5c0 4.2 3 7.2 7 8.5 4-1.3 7-4.3 7-8.5V6.5z" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"/>',
    up: '<path d="m7 14 5-5 5 5" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>'
  };
  function icon(name, label, cls) {
    var b = el("button", cls || "icon");
    b.type = "button";
    b.title = label;
    b.setAttribute("aria-label", label);
    var s = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    s.setAttribute("viewBox", "0 0 24 24");
    s.setAttribute("aria-hidden", "true");
    s.innerHTML = SVG[name];
    b.appendChild(s);
    return b;
  }
  function button(text, cls) {
    var b = el("button", "btn" + (cls ? " " + cls : ""), [text]);
    b.type = "button";
    return b;
  }
  var mac = /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);
  function grow(ta) {
    ta.addEventListener("input", function () {
      ta.style.height = "auto";
      ta.style.height = Math.min(ta.scrollHeight + 1, 200) + "px";
    });
  }

  // -- the API ----------------------------------------------------------
  // errorOf is what magpie answered a call with, in the viewer's language
  // where the shell has the words
  function errorOf(said) {
    var words = {
      claude_unavailable: "No agent can take it on this computer",
      link_unreachable: "The link can't be reached right now",
      link_closed: "The link takes no comments any more"
    }[said.code];
    var e = new Error(words ? t(words) : said.message || said.code);
    e.code = said.code;
    return e;
  }
  function api(op, body) {
    return fetch(C.api + "/comments", { method: "POST", body: JSON.stringify(Object.assign({ t: C.token, op: op }, body || {})), headers: { "Content-Type": "text/plain" }, cache: "no-store" })
      .then(function (r) {
        return r.json().catch(function () { return { error: { code: "unavailable", message: "magpie answered " + r.status } }; });
      }, function () {
        return { error: { code: "unavailable", message: t("magpie can't be reached") } };
      })
      .then(function (j) {
        if (j && j.error) throw errorOf(j.error);
        return j;
      });
  }

  // -- state ------------------------------------------------------------
  var threads = [], versions = [], agent = { can: "no_session" }, me = "", latest = C.version, shown = C.version;
  var base = C.base || (C.api || "").replace(/[^/]+\/_api$/, "");
  var mode = false, tab = "open", drawer = null, pop = null, hoverBox = null, dragBox = null, verBtn = null, verMenu = null, verKey = "";
  var moreBtn = null, moreMenu = null, srcDrawer = null, findBar = null, renamePop = null, followBar = null, traceInspectOn = false;
  var filterAuthor = "all", filterText = "", hashHandled = false;
  var THEME_KEY = KEPT + ".theme";
  var curTheme = (function () {
    try { var s = localStorage.getItem(THEME_KEY); if (s === "light" || s === "dark" || s === "system") return s; } catch (e) {}
    return C.theme === "light" || C.theme === "dark" ? C.theme : "system";
  })();
  var vpWidth = 0;
  function applyShellTheme(th) {
    curTheme = th === "light" || th === "dark" ? th : "system";
    if (curTheme === "system") delete document.documentElement.dataset.theme;
    else document.documentElement.dataset.theme = curTheme;
    try {
      if (curTheme === (C.theme || "system")) localStorage.removeItem(THEME_KEY);
      else localStorage.setItem(THEME_KEY, curTheme);
    } catch (e) {}
    toPage({ type: "theme", theme: curTheme });
  }
  function applyViewport(w) {
    vpWidth = w > 0 ? w : 0;
    document.body.classList.toggle("vp-framed", vpWidth > 0);
    frame.style.width = vpWidth > 0 ? Math.min(vpWidth, innerWidth) + "px" : "";
    drawPins();
  }
  function shellAPI(op, body) {
    return fetch(C.api + "/shell", {
      method: "POST",
      body: JSON.stringify(Object.assign({ t: C.token, op: op, version: C.pinned ? C.version : shown }, body || {})),
      headers: { "Content-Type": "text/plain" },
      cache: "no-store"
    }).then(function (r) {
      if (op === "export") {
        if (!r.ok) return r.json().catch(function () { return {}; }).then(function (j) { throw new Error((j && j.error && j.error.message) || ("magpie answered " + r.status)); });
        var fname = r.headers.get("X-Magpie-Filename") || ("artifact." + ((body && body.format) || "html"));
        return r.blob().then(function (blob) { return { blob: blob, filename: fname }; });
      }
      return r.json().catch(function () { return { error: { code: "unavailable", message: "magpie answered " + r.status } }; }).then(function (j) {
        if (j && j.error) throw errorOf(j.error);
        return j;
      });
    });
  }
  var placed = {}, pins = {}, pageFollows = false, pageThere = false;
  // caWant: the page's registration; caOK: the version it is of declares
  // customAnchors (magpie's word, with the list); caReg: both
  var caReg = null, caWant = null, caOK = false, caPlaced = {}, hotGen = 0, hotPending = null, hotWait = null;
  var roomSends = {}, roomSendStates = {};
  if (curTheme === "light" || curTheme === "dark") document.documentElement.dataset.theme = curTheme;
  function byId(id) {
    for (var i = 0; i < threads.length; i++) if (threads[i].id === id) return threads[i];
    return null;
  }
  // the threads on the version shown, by magpie's word (ListThreads in
  // comments.go); the others wait under the list
  function isHere(th) { return th.here !== false; }
  // loading: the list on its way, so a thread the page has just heard of
  // is waited for, not called missing
  var loading = null;
  // link: how the comments on the shared link stand (LinkState in
  // visitors.go); null when it has none
  var link = null;
  // visitorAgent: the agent a visitor's thread can be given to here, or why
  // it can't (visitorOffer in the gateway's artifacts_visitors.go)
  var visitorAgent = null;
  function load() { return fetchList("list"); }
  // "pull" has magpie ask the link for its comments first
  function fetchList(op) {
    var p = api(op, { version: C.pinned ? C.version : 0 }).then(function (j) {
      threads = j.threads || [];
      versions = Array.isArray(j.versions) ? j.versions : [];
      newer(Math.max(j.version || 0, versions.length ? versions[0].n || 0 : 0));
      agent = j.agent || { can: "no_session" };
      me = j.me || "";
      link = j.link || null;
      visitorAgent = j.visitorAgent || null;
      caOK = !!j.customAnchors;
      render();
      caSettle();
      if (!hashHandled) { hashHandled = true; openHashComment(); }
    }, function () {}).then(function () { if (loading === p) loading = null; });
    loading = p;
    return p;
  }
  // the agents a comment can go to here, the page's own first
  function sendAgents() {
    if (agent.can !== "available" || !agent.name) return [];
    return agent.agents && agent.agents.length ? agent.agents : [{ id: agent.id, name: agent.name }];
  }
  function agentName(id) {
    var as = agent.agents || [];
    for (var i = 0; i < as.length; i++) if (as[i].id === id) return as[i].name;
    if (visitorAgent && visitorAgent.id === id) return visitorAgent.name;
    return agent.id === id && agent.name ? agent.name : id;
  }
  // the viewer's last pick on this artifact
  var PICK = KEPT + ".agent";
  // who a send goes to: prefer (a thread's agent) if it can take it,
  // else the viewer's last pick, else the page's own
  function sendPick(prefer) {
    var ids = sendAgents().map(function (a) { return a.id; }), kept = null;
    try { kept = localStorage.getItem(PICK); } catch (e) {}
    return ids.indexOf(prefer) >= 0 ? prefer : ids.indexOf(kept) >= 0 ? kept : agent.id;
  }
  function whoName(c) {
    if (c.agent) return agentName(c.agent);
    return !c.author || c.author === me ? t("You") : c.author.slice(0, 8);
  }
  // who wrote c, for a line of its own. A visitor typed their name, so it
  // is never without the word that says so: one called "You" isn't you
  function whoNodes(c) {
    return c.visitor ? [el("bdi", null, [c.visitor]), el("span", "guest", [t("Visitor")])] : [whoName(c)];
  }
  function whereOf(th) {
    return th.label || (th.anchor ? th.anchor.name || "" : "") || t("The whole page");
  }

  // -- the page's runtime -----------------------------------------------
  function toPage(m) {
    m.magpie = MSG;
    try { frame.contentWindow.postMessage(m, "*"); } catch (e) {}
  }
  function sendPins() {
    var list = [];
    threads.filter(isHere).forEach(function (th) {
      if (th.anchor && th.anchor.path && (!th.resolved || drawer && tab === "resolved")) list.push({ id: th.id, path: th.anchor.path, x: th.anchor.x, y: th.anchor.y });
    });
    toPage({ type: "pins", list: list });
  }
  var asks = {}, askN = 0, composeReqs = {};
  window.addEventListener("message", function (e) {
    var d = e.data;
    // the page's own frame alone: another window's word is nothing here
    if (e.source !== frame.contentWindow || !d || d.magpie !== MSG) return;
    switch (d.type) {
      case "hello":
        pageThere = true;
        pageFollows = !!d.follows;
        pageHasDesktop = !!d.desktop;
        toPage({ type: "hi", grants: grantsOf(), delegated: activeDelegated.slice(), theme: curTheme, followUI: true });
        drawHWPill();
        if (hotPending) {
          var hp = hotPending;
          hotPending = null;
          toPage({ type: "hot-restore", gen: hp.gen, from: hp.from, data: hp.data, scroll: hp.scroll, focus: hp.focus });
        }
        toPage({ type: "mode", on: mode });
        sendPins();
        if (uiHello) sendUIState();
        break;
      case "hot-snapshotted":
        if (hotWait && hotWait.gen === d.gen) hotWait.done(d);
        break;
      case "hot-restart":
        hotReload(latest, d.required === "hard-reload");
        break;
      case "placed":
        placed = d.map || {};
        drawPins();
        break;
      case "ca-reg":
        caWant = d.on ? d : null;
        caSettle();
        if (caWant && !caOK && !loading) load();
        break;
      case "ca-placed":
        caPlaced = d.map || {};
        drawPins();
        break;
      case "ca-compose":
        var openedCA = openComposer({ anchor: d.anchor, label: d.label, detail: d.detail, at: d.at });
        if (d.req) toPage({ type: "composed", req: d.req, opened: openedCA });
        break;
      case "ca-open": {
        var fRect = frame.getBoundingClientRect();
        openCard(d.id, d.at ? { x: fRect.left + d.at.x, y: fRect.top + d.at.y } : null, null, true);
        break;
      }
      case "ca-enter":
        setMode(true);
        break;
      case "ca-exit":
        setMode(false);
        break;
      case "ca-claude-open":
        openCard(d.id, null, null, true);
        break;
      case "ca-claude-stop":
        api("stop", { thread: d.id, page: true, version: C.pinned ? C.version : 0 }).then(load, function () {});
        break;
      case "ca-ui-set":
        caHandleUISet(d);
        break;
      case "hover":
        drawHover(d.rect);
        break;
      case "drag-box":
        drawDragBox(d.rect);
        break;
      case "find-result":
        updateFindCount(d.current | 0, d.total | 0);
        break;
      case "room-peers":
        drawFollowBar(Array.isArray(d.peers) ? d.peers : [], d.following || null);
        break;
      case "compose":
        if (!mode && !d.req) break;
        var opened = openComposer({ anchor: d.anchor, label: d.label, quote: d.quote, at: d.at, text: d.text, send: d.send });
        if (d.req) toPage({ type: "composed", req: d.req, opened: opened });
        break;
      case "send":
        // the page asks to send a comment to the agent: the viewer sees it
        // in the composer, and sends it or not
        sendFromPage(d);
        break;
      case "room-can-send":
        (loading || Promise.resolve()).then(function () {
          toPage({ type: "room-can-sent", req: d.req, can: agent.can === "available" ? "available" : "no_session" });
        });
        break;
      case "room-send":
        roomSendFromPage(d);
        break;
      case "escape":
        if (saving) saving.done(false);
        else if (desktopAsk) desktopAsk.done(false);
        else if (fAsk) fAsk.done("dismissed");
        else if (cAsk) cAsk.done("dismissed");
        else if (dAsk) dAsk.done("dismissed");
        else if (pAsk) pAsk.done("dismissed");
        else if (devAsk) devAsk.done("dismissed");
        else if (callAsk) callAsk.done("dismissed");
        else if (mAsk) mAsk.done("dismissed");
        else if (perms) perms.done();
        else if (pop) closePop();
        else if (mode) setMode(false);
        break;
      case "answer":
        if (asks[d.id]) asks[d.id](d);
        break;
      case "save":
        askSave(d);
        break;
      case "tts-line":
        readLine(d);
        break;
      case "tts-state":
        drawReading(d.state);
        if (d.state === "starting" || d.state === "speaking") { soundOn = true; syncSoundBtn(); }
        break;
      case "tts-sound-button":
        setSoundBtn(d);
        break;
      case "tts-mute":
        soundOn = false;
        syncSoundBtn();
        break;
      case "dict-start":
        startDict(d);
        break;
      case "dict-stop":
        if (dict) stopDict(dict, d.viewer ? "viewer_stopped" : "stopped");
        break;
      case "dict-ask":
        (grantOf() === "prompt" && !dict ? askDictation() : Promise.resolve()).then(function () {
          toPage({ type: "grants", req: d.req, grants: grantsOf() });
        });
        break;
      case "perms":
        if (asking()) toPage({ type: "perms-closed", req: d.req });
        else openPerms(d.req, d.serves || {});
        break;
      case "mcp":
        mcpOp(d);
        break;
      case "mcp-cancel":
        if (mcalls[d.req]) mcalls[d.req].abort();
        break;
      case "files":
        filesOp(d);
        break;
      case "comment":
        commentOp(d);
        break;
      case "comments-ask":
        (cGrantOf() === "prompt" ? askComments() : Promise.resolve()).then(function () {
          toPage({ type: "grants", req: d.req, grants: grantsOf() });
        });
        break;
      case "files-ask":
        filesAskFor().then(function () {
          toPage({ type: "grants", req: d.req, grants: grantsOf() });
        });
        break;
      case "mcp-ask":
        mcpAskFor(d.servers).then(function () {
          toPage({ type: "grants", req: d.req, grants: grantsOf() });
        });
        break;
      case "paste-ask":
        (pGrantOf() === "prompt" ? askPaste() : Promise.resolve()).then(function () {
          toPage({ type: "grants", req: d.req, grants: grantsOf() });
        });
        break;
      case "paste-read":
        pasteOp(d);
        break;
      case "dev-ask":
        devAskFor(Array.isArray(d.devices) ? d.devices : []).then(function (newlyGranted) {
          toPage({ type: "grants", req: d.req, grants: grantsOf(), delegated: activeDelegated.slice() });
          if (newlyGranted) {
            syncFrameAllow();
            drawHWPill();
            setTimeout(function () { hotReload(shown, false, shown); }, 40);
          }
        });
        break;
      case "ui-hello":
        uiHello = true;
        sendUIState();
        break;
      case "ui-action":
        handleUIAction(d);
        break;
      case "call-rpc":
        handleCallRPC(d);
        break;
      case "desktop-rpc":
        handleDesktopRPC(d);
        break;
    }
  });
  frame.addEventListener("load", function () {
    pageThere = false;
    uiAvoidRect = null;
    drawReading("idle");
    if (soundBtn) { soundBtn.remove(); soundBtn = null; }
    caReg = caWant = null;
    caPlaced = {};
    // the page that asked is gone: so is its dictation
    if (dict) endDict(dict, "hidden");
    // and its voice call, with the microphone and the question for it
    if (callSess) endCallSess("hidden");
    // and its MCP calls, and the question it asked
    Object.keys(mcalls).forEach(function (k) { mcalls[k].abort(); });
    if (mAsk) mAsk.done("dismissed");
    if (fAsk) fAsk.done("dismissed");
    if (cAsk) cAsk.done("dismissed");
    if (pAsk) pAsk.done("dismissed");
    if (devAsk) devAsk.done("dismissed");
    if (desktopAsk) desktopAsk.done(false);
    if (perms) perms.done();
    placed = {};
    drawPins();
  });

  // -- hot reload handoff -----------------------------------------------
  // openAgain opens the page afresh. At an address with a #part, setting
  // src only scrolls there: the page would run on, with the version and
  // the devices it was opened with. There the frame is put in again, which
  // opens it with what it is allowed now; elsewhere src does, and the page
  // shows until the next one does.
  function openAgain() {
    var up = frame.parentNode, next = frame.nextSibling, part = location.hash;
    if (part) up.removeChild(frame);
    frame.src = C.src + part;
    if (part) up.insertBefore(frame, next);
  }
  function hotReload(newVer, hard, prevVer) {
    if (hard || !pageThere) {
      hotPending = null;
      openAgain();
      return;
    }
    if (!prevVer) prevVer = shown;
    var gen = ++hotGen;
    var finished = false;
    var go = function (snap) {
      if (finished) return;
      finished = true;
      if (hotWait && hotWait.gen === gen) hotWait = null;
      if (snap) {
        hotPending = {
          gen: gen,
          from: { ver: String(prevVer), handoff: snap.handoff || "empty" },
          data: snap.data || {},
          scroll: snap.scroll || null,
          focus: snap.focus || null
        };
      }
      openAgain();
    };
    var timer = setTimeout(function () { go({ handoff: "snapshot_timeout", data: {} }); }, 900);
    hotWait = { gen: gen, done: function (d) { clearTimeout(timer); go(d); } };
    toPage({ type: "hot-snapshot", gen: gen, fromVer: String(prevVer), toVer: String(newVer), timeoutMs: 800 });
  }

  // -- customAnchors / comments.ui bridge -------------------------------
  // the threads' ids, anchors and counts go only to a page whose version
  // declares customAnchors: any page can post what the runtime does
  function caSettle() {
    var reg = caOK ? caWant : null;
    if (reg === caReg) return;
    caReg = reg;
    if (!reg) { caPlaced = {}; drawPins(); return; }
    caSendThreads();
    caSendUI();
  }
  function caSendThreads() {
    if (!caReg) return;
    var list = threads.filter(isHere).map(function (th) {
      var anc = th.anchor ? (th.anchor.name || th.anchor.path || "") : "";
      return { id: th.id, anchor: anc, resolved: !!th.resolved, active: !!(pop && pop.thread === th.id) };
    });
    toPage({ type: "ca-threads", threads: list });
    if (caReg.claude) {
      threads.filter(isHere).forEach(function (th) {
        if (!th.run) return;
        toPage({ type: "ca-claude", info: { id: th.id, state: th.run.state === "waiting" ? "queued" : th.run.state, canOpen: true, canStop: th.run.state === "working" || th.run.state === "waiting" } });
      });
    }
  }
  function buildUIState() {
    var cm = {};
    threads.filter(isHere).forEach(function (th) {
      var anc = th.anchor ? (th.anchor.name || th.anchor.path || "") : "";
      var open = !!(pop && pop.thread === th.id);
      cm[th.id] = {
        anchor: anc, resolved: !!th.resolved,
        display: open ? { type: "card", expanded: true } : { type: "pin" },
        hovered: false, messageCount: th.comments ? th.comments.length : 1,
        claude: th.run && (th.run.state === "working" || th.run.state === "waiting") ? { state: th.run.state === "waiting" ? "queued" : "working" } : undefined
      };
    });
    var comp = pop && pop.composer ? { anchor: pop.anchorName || "", sendToClaude: agent.can === "available" } : null;
    return { comments: cm, composer: comp };
  }
  function caSendUI() {
    if (!caReg || !caReg.ui) return;
    toPage({ type: "ca-ui", state: buildUIState() });
  }
  function caHandleUISet(d) {
    var p = d.patch || {}, landed = false;
    if (p.comments && typeof p.comments === "object") {
      Object.keys(p.comments).forEach(function (id) {
        var disp = p.comments[id] && p.comments[id].display;
        if (disp && disp.type === "card") openCard(id, null, null, true);
        else if ((disp === null || (disp && disp.type === "pin")) && pop && pop.thread === id) closePop();
      });
    }
    if (p.composer === null) {
      if (pop && pop.composer) closePop();
    } else if (p.composer && typeof p.composer === "object") {
      openComposer({ anchor: p.composer.anchor, at: p.composer.at, label: p.composer.label, detail: p.composer.detail });
    }
    if (p.focus && typeof p.focus === "object") {
      if (pop && pop.thread === p.focus.id) {
        var ta = pop.node.querySelector("textarea");
        if (p.focus.on === "reply" && ta) { ta.focus(); landed = true; }
        else { pop.node.focus(); landed = true; }
      }
    }
    toPage({ type: "ca-ui-done", req: d.req, state: buildUIState(), landed: landed });
  }

  // ask the page's onSendToClaude listeners first (up to 130s)
  function askPage(req) {
    if (!pageThere) return Promise.resolve({ handled: false });
    var id = ++askN;
    return new Promise(function (res) {
      var timer = setTimeout(function () { delete asks[id]; toPage({ type: "abort", id: id }); res({ handled: false }); }, 130000);
      asks[id] = function (d) { clearTimeout(timer); delete asks[id]; res({ handled: !!d.handled, reply: d.reply }); };
      toPage({ type: "ask", id: id, text: req.text, anchor: req.anchor, label: req.label });
    });
  }

  // -- comment mode -----------------------------------------------------
  function setMode(on) {
    if (on === mode) return;
    if (!on && pop && pop.dirty && pop.dirty()) return;
    mode = on;
    if (on) closeVerMenu();
    else { drawHover(null); if (pop && pop.composer) closePop(); }
    toPage({ type: "mode", on: on });
    render();
  }
  function drawHover(r) {
    if (!r || !mode || pop) {
      if (hoverBox) { hoverBox.remove(); hoverBox = null; }
      return;
    }
    if (!hoverBox) { hoverBox = el("div", "hover noev"); ui.insertBefore(hoverBox, ui.firstChild); }
    var f = frame.getBoundingClientRect();
    hoverBox.style.left = f.left + r.x - 2 + "px";
    hoverBox.style.top = f.top + r.y - 2 + "px";
    hoverBox.style.width = r.w + 4 + "px";
    hoverBox.style.height = r.h + 4 + "px";
  }
  function drawDragBox(r) {
    if (!r || !mode) {
      if (dragBox) { dragBox.remove(); dragBox = null; }
      return;
    }
    if (!dragBox) { dragBox = el("div", "dragbox noev"); ui.insertBefore(dragBox, ui.firstChild); }
    var f = frame.getBoundingClientRect();
    dragBox.style.left = f.left + r.x + "px";
    dragBox.style.top = f.top + r.y + "px";
    dragBox.style.width = r.w + "px";
    dragBox.style.height = r.h + "px";
  }

  // -- pins -------------------------------------------------------------
  function drawPins() {
    var f = frame.getBoundingClientRect(), n = 0, seen = {};
    threads.filter(isHere).forEach(function (th) {
      if (!th.anchor || (!th.anchor.path && !th.anchor.name)) return;
      n++;
      var at = (caReg && caPlaced[th.id]) || placed[th.id];
      if (!at || (th.resolved && !(drawer && tab === "resolved"))) return;
      if (caReg && !mode && !caReg.pinsOutsideMode && !(pop && pop.thread === th.id)) return;
      seen[th.id] = true;
      var p = pins[th.id];
      if (!p) {
        p = pins[th.id] = el("button", "pin");
        p.type = "button";
        p.addEventListener("click", function () { openCard(th.id); });
        ui.insertBefore(p, ui.firstChild);
      }
      var cur = byId(th.id);
      p.textContent = String(n);
      p.setAttribute("aria-label", whereOf(cur));
      p.title = cur.comments && cur.comments[0] ? cur.comments[0].text.slice(0, 80) : "";
      p.classList.toggle("resolved", !!cur.resolved);
      p.classList.toggle("working", !!(cur.run && (cur.run.state === "working" || cur.run.state === "waiting")));
      p.classList.toggle("open", !!(pop && pop.thread === th.id));
      // where the page says its box goes, beside the words it is on; a page
      // that places its own anchors says a point, and the box hangs over it.
      // It shows while its place is in the frame, and stays inside that.
      var box = typeof at.left === "number" && typeof at.top === "number";
      var x = f.left + (box ? at.left : at.x - 4), y = f.top + (box ? at.top : at.y - 22);
      var off = box ? x + 13 < f.left || y + 13 < f.top || x + 13 > f.right || y + 13 > f.bottom
        : at.x < -4 || at.y < -4 || at.x > f.width + 4 || at.y > f.height + 4;
      p.style.display = off ? "none" : "";
      p.style.left = Math.min(box ? Math.max(x, f.left) : x, f.right - 28) + "px";
      p.style.top = Math.min(Math.max(y + 26, f.top + 28), f.bottom) + "px";
      p.dataset.tip = box ? at.tip : "bl";
    });
    Object.keys(pins).forEach(function (id) {
      if (!seen[id]) { pins[id].remove(); delete pins[id]; }
    });
  }

  // -- popovers ---------------------------------------------------------
  // the microphone in use, and the box it writes in: it stops listening when
  // that box goes, since nothing would show that it still does
  var mic = null;
  function stopMic(within) {
    if (!mic || within && !within.contains(mic.at)) return;
    var m = mic;
    mic = null;
    try { m.rec.abort(); } catch (e) {}
    // an engine may say no end after an abort
    if (m.rec.onend) m.rec.onend();
  }
  function closePop() {
    if (!pop) return;
    var p = pop;
    pop = null;
    stopMic(p.node);
    if (p.plain) p.plain.end();
    p.node.classList.remove("in");
    setTimeout(function () { p.node.remove(); }, 120);
    if (p.onClose) p.onClose();
    if (caReg && p.composer) toPage({ type: "ca-composing", on: false });
    if (caReg && caReg.ui) caSendUI();
    drawPins();
  }
  // place node near point (x, y) in the window, inside it
  var uiAvoidRect = null;
  function place(node, x, y) {
    ui.appendChild(node);
    var w = node.offsetWidth, h = node.offsetHeight, W = innerWidth, H = innerHeight;
    var left = x + 14, top = y - 20;
    if (left + w > W - 12) left = Math.max(12, x - w - 14);
    if (top + h > H - 12) top = Math.max(12, H - h - 12);
    if (top < 12) top = 12;
    if (uiAvoidRect) {
      var a = uiAvoidRect, gap = 8;
      var hits = left < a.right + gap && left + w > a.left - gap && top < a.bottom + gap && top + h > a.top - gap;
      if (hits) {
        if (a.bottom + gap + h <= H - 12) top = a.bottom + gap;
        else if (a.top - gap - h >= 12) top = a.top - gap - h;
        else if (a.right + gap + w <= W - 12) left = a.right + gap;
        else if (a.left - gap - w >= 12) left = a.left - gap - w;
      }
    }
    node.style.left = left + "px";
    node.style.top = top + "px";
    node.style.transformOrigin = (left > x ? "0 " : "100% ") + Math.max(0, Math.min(h, y - top)) + "px";
    requestAnimationFrame(function () { node.classList.add("in"); });
  }
  // how long a question, or a composer the page opened, waits before its
  // buttons take a click: a click meant for the page, under where it
  // appears, answers nothing
  var ARM = 400;
  function holdClicks(node, ready) {
    var until = Infinity;
    ready.then(function () { until = Date.now() + ARM; });
    node.addEventListener("click", function (e) {
      if (Date.now() < until) { e.stopPropagation(); e.preventDefault(); }
    }, true);
  }
  // an artifact's own window (claude.use("desktop")) looks as its page set
  // it: see-through, or kept on top, over this very question. The gateway
  // holds every one of them plain from here to end(); ready is once they
  // are, or once it has said there are none to hold (another computer's
  // viewer has none). What the page says of itself decides nothing here.
  function holdPlain() {
    var id = "", over = false, keep = 0;
    var off = function () { desktopPost({ ask: "off", id: id }, true).catch(function () {}); };
    var h = {
      id: function () { return id; },
      end: function () {
        if (over) return;
        over = true;
        clearInterval(keep);
        removeEventListener("pagehide", h.end);
        if (id) off();
      }
    };
    addEventListener("pagehide", h.end);
    h.ready = desktopPost({ ask: "on" }).then(function (j) {
      if (!j || !j.ok || typeof j.value !== "string") return;
      id = j.value;
      if (over) return off();
      keep = setInterval(function () { desktopPost({ ask: "keep", id: id }).catch(function () {}); }, 45000);
    }, function () {});
    return h;
  }
  // a question's buttons: dead until the windows are plain and it has been
  // up for ARM, since a click already on its way answers nothing
  function armAsk(btns) {
    var plain = holdPlain(), timer = 0, over = false;
    btns.forEach(function (b) { b.disabled = true; });
    plain.ready.then(function () {
      if (!over) timer = setTimeout(function () { btns.forEach(function (b) { b.disabled = false; }); }, ARM);
    });
    return { id: plain.id, end: function () { over = true; clearTimeout(timer); plain.end(); } };
  }
  // the viewer is asked one thing at a time: a second question over the
  // first would be answered by a click meant for the one below it
  function asking() { return !!(saving || dAsk || fAsk || cAsk || mAsk || pAsk || devAsk || callAsk || desktopAsk); }
  function composerBox(opts) {
    // opts: placeholder, submit(text, agent: who it goes to, or false)
    // -> Promise, onEsc, agent: who a send goes to first; alone: it goes
    // to none; most: the characters it may hold
    var ta = el("textarea");
    ta.placeholder = opts.placeholder;
    ta.rows = 1;
    if (opts.most) ta.maxLength = opts.most;
    grow(ta);
    var err = el("div", "err");
    var go = button(opts.submitWord, "primary"), send = null, more = null, sendBox = null, menu = null;
    var agents = opts.alone ? [] : sendAgents(), to = agents.length ? sendPick(opts.agent) : "";
    if (agents.length) sendBox = send = button(t("Send to {agent}", { agent: agentName(to) }));
    // another agent: picked from the menu beside the button, which sends
    // to the one picked last
    if (agents.length > 1) {
      more = icon("chevron", t("Choose an agent"), "btn more");
      more.setAttribute("aria-haspopup", "menu");
      more.setAttribute("aria-expanded", "false");
      sendBox = el("span", "split", [send, more]);
      more.addEventListener("click", function () { if (menu) closeMenu(true); else openMenu(); });
    }
    var row = el("div", "row", [err, sendBox, go]);
    var attached = [], imgsWrap = null, imgInput = null;
    if (opts.images) {
      imgsWrap = el("div", "cimgs");
      imgInput = el("input");
      imgInput.type = "file";
      imgInput.accept = "image/jpeg,image/png,image/webp,image/gif";
      imgInput.multiple = true;
      imgInput.style.display = "none";
      var imgBtn = icon("image", t("Attach image"));
      imgBtn.addEventListener("click", function () { imgInput.click(); });
      row.insertBefore(imgBtn, err);
      row.appendChild(imgInput);
      var drawImgs = function () {
        imgsWrap.textContent = "";
        imgsWrap.style.display = attached.length ? "" : "none";
        attached.forEach(function (id, idx) {
          var im = el("img");
          im.src = C.api + "/comment-image/" + encodeURIComponent(id) + "?t=" + encodeURIComponent(C.token);
          var rm = el("button", "", ["×"]);
          rm.type = "button";
          rm.setAttribute("aria-label", t("Remove image"));
          rm.addEventListener("click", function () { attached.splice(idx, 1); drawImgs(); });
          imgsWrap.appendChild(el("div", "cimg", [im, rm]));
        });
      };
      var uploadImg = function (file) {
        if (!file || attached.length >= 4) return;
        if (!/^image\/(jpeg|png|webp|gif)$/.test(file.type)) return;
        fetch(C.api + "/comment-image", { method: "POST", body: file, headers: { "Content-Type": file.type, "X-Magpie-Token": C.token }, cache: "no-store" })
          .then(function (r) { return r.json(); })
          .then(function (j) {
            if (j && j.id && attached.length < 4) { attached.push(j.id); drawImgs(); }
            else if (j && j.error) err.textContent = j.error.message || j.error.code;
          }, function () {});
      };
      imgInput.addEventListener("change", function () {
        Array.prototype.slice.call(imgInput.files || []).forEach(uploadImg);
        imgInput.value = "";
      });
      ta.addEventListener("paste", function (e) {
        var items = e.clipboardData && e.clipboardData.items;
        if (!items) return;
        for (var i = 0; i < items.length; i++) {
          if (items[i].kind === "file" && /^image\/(jpeg|png|webp|gif)$/.test(items[i].type)) {
            uploadImg(items[i].getAsFile());
          }
        }
      });
      drawImgs();
    }
    var SR = window.SpeechRecognition || window.webkitSpeechRecognition;
    if (SR) {
      var rec = null;
      var micBtn = icon("mic", t("Dictate"));
      micBtn.addEventListener("click", function () {
        if (rec) { try { rec.stop(); } catch (e) {} return; }
        stopMic();
        try {
          var r = new SR();
          r.lang = TAGS[lang] || "en";
          r.interimResults = false;
          r.continuous = false;
          rec = r;
          mic = { rec: r, at: ta };
          micBtn.classList.add("rec");
          r.onresult = function (ev) {
            if (rec !== r) return;
            var said = "";
            for (var i = ev.resultIndex; i < ev.results.length; i++) {
              if (ev.results[i].isFinal && ev.results[i][0]) said += ev.results[i][0].transcript;
            }
            if (said.trim()) {
              ta.value = (ta.value ? ta.value.trimEnd() + " " : "") + said.trim();
              ta.dispatchEvent(new Event("input"));
              ta.focus();
            }
          };
          r.onend = r.onerror = function () {
            if (mic && mic.rec === r) mic = null;
            if (rec !== r) return;
            rec = null;
            micBtn.classList.remove("rec");
          };
          r.start();
        } catch (e) { rec = mic = null; micBtn.classList.remove("rec"); }
      });
      row.insertBefore(micBtn, row.firstChild);
    }
    var box = el("div", "compose", [ta, imgsWrap, row]);
    function pick(id) {
      to = id;
      send.textContent = t("Send to {agent}", { agent: agentName(id) });
      try { localStorage.setItem(PICK, id); } catch (e) {}
    }
    function outside(e) { if (menu && !menu.contains(e.target) && !more.contains(e.target)) closeMenu(); }
    function lost() { closeMenu(); }
    function closeMenu(focus) {
      if (!menu) return;
      menu.remove();
      menu = null;
      more.setAttribute("aria-expanded", "false");
      document.removeEventListener("pointerdown", outside, true);
      removeEventListener("blur", lost);
      if (focus) more.focus();
    }
    function openMenu() {
      menu = el("div", "menu");
      menu.setAttribute("role", "menu");
      menu.setAttribute("aria-label", t("Choose an agent"));
      var items = agents.map(function (a) {
        var tick = document.createElementNS("http://www.w3.org/2000/svg", "svg");
        tick.setAttribute("viewBox", "0 0 24 24");
        tick.setAttribute("aria-hidden", "true");
        tick.setAttribute("class", "tick");
        if (a.id === to) tick.innerHTML = SVG.check;
        var it = el("button", "mi", [tick, el("span", null, [a.name])]);
        it.type = "button";
        it.tabIndex = -1;
        it.setAttribute("role", "menuitemradio");
        it.setAttribute("aria-checked", String(a.id === to));
        it.addEventListener("click", function () { pick(a.id); closeMenu(true); });
        menu.appendChild(it);
        return it;
      });
      menu.addEventListener("keydown", function (e) {
        var i = items.indexOf(document.activeElement), n = items.length;
        if (e.key === "ArrowDown" || e.key === "ArrowUp" || e.key === "Home" || e.key === "End") {
          e.preventDefault();
          i = e.key === "Home" ? 0 : e.key === "End" ? n - 1 : (i + (e.key === "ArrowDown" ? 1 : n - 1)) % n;
          items[i].focus();
        } else if (e.key === "Escape") {
          // the menu only: the composer stays open
          e.preventDefault();
          closeMenu(true);
        } else if (e.key === "Tab") {
          closeMenu();
        }
      });
      box.appendChild(menu);
      // under the button when it fits, else over it; right edges aligned,
      // growing from the button
      var r = sendBox.getBoundingClientRect(), h = menu.offsetHeight, below = r.bottom + 4 + h <= innerHeight - 8 || r.top - 4 - h < 8;
      menu.style.right = Math.max(8, innerWidth - r.right) + "px";
      if (below) menu.style.top = r.bottom + 4 + "px";
      else menu.style.bottom = innerHeight - r.top + 4 + "px";
      menu.style.transformOrigin = "100% " + (below ? "0" : "100%");
      more.setAttribute("aria-expanded", "true");
      document.addEventListener("pointerdown", outside, true);
      addEventListener("blur", lost);
      requestAnimationFrame(function () { if (menu) menu.classList.add("in"); });
      (items[agents.map(function (a) { return a.id; }).indexOf(to)] || items[0]).focus();
    }
    // held: just opened by the page's word, nothing posts yet (a click or
    // a key the viewer meant for the page lands here otherwise)
    var busy = false, held = false;
    function sync() {
      var empty = !ta.value.trim();
      go.disabled = empty || busy || held;
      if (send) send.disabled = empty || busy || held;
      if (more) more.disabled = busy || held;
    }
    function submit(toAgent) {
      var text = ta.value.trim();
      if (!text || busy || held) return;
      busy = true;
      sync();
      err.textContent = "";
      closeMenu();
      opts.submit(text, toAgent && to, attached.slice()).then(function () {
        busy = false;
        ta.value = "";
        if (attached.length) { attached.length = 0; if (imgsWrap) { imgsWrap.textContent = ""; imgsWrap.style.display = "none"; } }
        sync();
      }, function (e) {
        busy = false;
        sync();
        err.textContent = t("Couldn't post: {error}", { error: e.message });
      });
    }
    ta.addEventListener("input", sync);
    ta.addEventListener("keydown", function (e) {
      if (e.key === "Enter" && (mac ? e.metaKey : e.ctrlKey)) {
        e.preventDefault();
        submit(!!e.shiftKey && !!send);
      } else if (e.key === "Escape") {
        e.preventDefault();
        if (opts.onEsc) opts.onEsc();
      }
    });
    go.addEventListener("click", function () { submit(false); });
    if (send) send.addEventListener("click", function () { submit(true); });
    if (opts.title) {
      if (send) send.title = (mac ? "⌘⇧↩" : "Ctrl+Shift+Enter");
      go.title = (mac ? "⌘↩" : "Ctrl+Enter");
    }
    sync();
    return {
      node: box, ta: ta, set: function (v) { ta.value = v; ta.dispatchEvent(new Event("input")); }, send: send,
      hold: function (ready) {
        held = true;
        ready.then(function () { setTimeout(function () { held = false; sync(); }, ARM); });
        sync();
      }
    };
  }

  // a new thread at an anchor (null: the whole page)
  function openComposer(o) {
    if (pop && pop.dirty && pop.dirty()) return false;
    closePop();
    drawHover(null);
    var f = frame.getBoundingClientRect();
    var x = o.at ? f.left + o.at.x : innerWidth / 2, y = o.at ? f.top + o.at.y : innerHeight / 3;
    var node = el("div", "pop");
    node.setAttribute("role", "dialog");
    var close = icon("close", t("Close"));
    node.appendChild(el("div", "head", [el("div", "where", [o.label || t("The whole page")]), close]));
    if (o.quote) node.appendChild(el("div", "quote", [o.quote]));
    var c = composerBox({
      placeholder: t("Add a comment"), submitWord: t("Comment"), title: true, images: true,
      onEsc: function () { closePop(); },
      // closed once the thread is made, not once the list is back: the
      // page may ask again at once
      submit: function (text, toAgent, imgs) { return startThread(o, text, toAgent, function () { if (pop && pop.node === node) closePop(); }, imgs); }
    });
    node.appendChild(c.node);
    close.addEventListener("click", closePop);
    pop = { node: node, composer: true, anchorName: o.anchor ? (o.anchor.name || o.anchor.path || "") : "", dirty: function () { return !!c.ta.value.trim(); }, onClose: o.onClose };
    if (caReg) toPage({ type: "ca-composing", on: true });
    if (caReg && caReg.ui) caSendUI();
    place(node, x, y);
    if (o.text) c.set(o.text);
    // every composer here is opened by the page's word: the viewer reads
    // it before anything posts, and a key goes to the text, never to Send
    pop.plain = holdPlain();
    c.hold(pop.plain.ready);
    c.ta.focus();
    return true;
  }
  // made: called once the thread is, after o.done (a composer closed
  // first would tell the page it wasn't sent). The thread is of the
  // version shown: a pinned one stays, however many come out after it.
  function startThread(o, text, toAgent, made, imgs) {
    var body = { anchor: o.anchor || null, label: o.label || "", detail: o.detail || "", quote: o.quote || "", text: text, version: shown };
    if (imgs && imgs.length) body.images = imgs;
    var go = function () {
      return api("create", Object.assign({ send: !!toAgent, agent: toAgent || "" }, body)).then(function (j) {
        if (o.done) o.done(j, toAgent);
        if (made) made();
        return load();
      });
    };
    if (!toAgent) return go();
    return askPage({ text: text, anchor: o.anchor ? o.anchor.path : null, label: o.label }).then(function (a) {
      if (!a.handled) return go();
      // the page did it: a plain comment, and its line beside it
      toAgent = false;
      return go().then(function () { if (a.reply) flash(a.reply); });
    });
  }
  function flash(text) {
    var n = el("div", "pop in noev", [el("div", "compose", [String(text).slice(0, 500)])]);
    n.style.left = "50%";
    n.style.bottom = "64px";
    n.style.transform = "translateX(-50%)";
    ui.appendChild(n);
    setTimeout(function () { n.remove(); }, 4000);
  }

  // -- downloads --------------------------------------------------------
  // a file the page offers: the viewer is asked here, at magpie's origin,
  // one file at a time, and it is saved only on their Save. The page's
  // word is checked again: it may post without its runtime.
  var EXTS = /\.(gif|png|jpe?g|webp|mp4|webm|txt|json|md|docx|pptx|epub|csv|ics|ttf|html|svg|pdf|xlsx|zip|fig)$/i, MAXSAVE = 64 << 20;
  var saving = null;
  function sizeOf(n) {
    var u = n < 1024 ? ["byte", n] : n < 1048576 ? ["kilobyte", n / 1024] : ["megabyte", n / 1048576];
    try { return new Intl.NumberFormat(TAGS[lang], { style: "unit", unit: u[0], unitDisplay: "short", maximumFractionDigits: u[0] === "byte" ? 0 : 1 }).format(u[1]); } catch (e) { return Math.round(u[1]) + " " + u[0]; }
  }
  function askSave(d) {
    var answer = function (a) { a.type = "saved"; a.req = d.req; toPage(a); };
    var name = typeof d.filename === "string" ? d.filename : "";
    if (!(d.blob instanceof Blob) || !d.blob.size || !name || name.length > 240 || /[\/\\\u0000-\u001f\u007f]/.test(name) || /^\./.test(name) || !EXTS.test(name)) return answer({ error: "bad_request" });
    if (d.blob.size > MAXSAVE) return answer({ error: "too_large" });
    if (asking() || perms) return answer({ error: "rate_limited" });
    confirmSave(name, d.blob.size).then(function (ok) {
      if (!ok) return answer({ error: "declined" });
      hand(d.blob, name);
      answer({ status: "saved" });
    });
  }
  // the viewer is asked to save a file of this name and size: true on Save
  function confirmSave(name, size) {
    var node = el("div", "pop save");
    node.setAttribute("role", "alertdialog");
    var q = el("div", "ask", [t("Save “{name}”?", { name: name })]);
    q.id = "save-q";
    node.setAttribute("aria-labelledby", "save-q");
    var no = button(t("Cancel")), yes = button(t("Save"), "primary");
    node.appendChild(q);
    node.appendChild(el("div", "size", [sizeOf(size)]));
    node.appendChild(el("div", "acts", [no, yes]));
    var arm = armAsk([no, yes]);
    var timer = setTimeout(function () { mine.done(false); }, 60000);
    var mine = {};
    var p = new Promise(function (res) {
      mine.done = function (ok) {
        if (saving !== mine) return;
        saving = null;
        clearTimeout(timer);
        arm.end();
        node.classList.remove("in");
        setTimeout(function () { node.remove(); }, 120);
        res(ok);
      };
    });
    saving = mine;
    no.addEventListener("click", function () { mine.done(false); });
    yes.addEventListener("click", function () { mine.done(true); });
    ui.appendChild(node);
    node.getBoundingClientRect();
    node.classList.add("in");
    return p;
  }
  // the bytes handed to the viewer's device as a file: never a page of
  // magpie's origin that could be opened
  function hand(blob, name) {
    var url = URL.createObjectURL(new Blob([blob], { type: "application/octet-stream" }));
    var a = el("a");
    a.href = url;
    a.download = name;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(function () { URL.revokeObjectURL(url); }, 60000);
  }

  // -- reading aloud ----------------------------------------------------
  // the page's tts: each line's audio is asked for here, with the shell's
  // token, and handed to the page to play; while it reads, a Stop sits
  // at the bottom, and Escape stops it too
  var readingBar = null, soundBtn = null, soundOn = true;
  function readLine(d) {
    var answer = function (a) { a.type = "tts-audio"; a.req = d.req; toPage(a); };
    if (typeof d.text !== "string" || typeof d.voice !== "string") return answer({ error: "upstream_error" });
    var body = { t: C.token, text: d.text, voice: d.voice, version: C.pinned ? C.version : 0 };
    if (typeof d.language === "string" && d.language) body.language = d.language;
    fetch(C.api + "/tts", { method: "POST", body: JSON.stringify(body), headers: { "Content-Type": "text/plain" }, cache: "no-store" })
      .then(function (r) {
        if (r.ok) return r.blob().then(function (b) { answer({ blob: b }); });
        var after = parseFloat(r.headers.get("Retry-After") || "");
        return r.json().catch(function () { return {}; }).then(function (j) {
          var e = (j && j.error) || {};
          var a = { error: e.code || "upstream_error", message: e.message || "" };
          if (isFinite(after) && after > 0) a.retryAfterMs = after * 1000;
          answer(a);
        });
      }, function () { answer({ error: "unavailable", message: t("magpie can't be reached") }); });
  }
  function syncSoundBtn() {
    if (!soundBtn) return;
    soundBtn.setAttribute("aria-pressed", String(!soundOn));
    var lbl = soundOn ? t("Mute") : t("Unmute");
    soundBtn.title = lbl;
    soundBtn.setAttribute("aria-label", lbl);
    var s = soundBtn.querySelector("svg");
    if (s) s.innerHTML = soundOn ? SVG.soundOn : SVG.soundOff;
  }
  function setSoundBtn(d) {
    var r = d.rect;
    if (!r || !(r.w > 0 && r.h > 0)) {
      if (soundBtn) { soundBtn.remove(); soundBtn = null; }
      if (d.req) toPage({ type: "tts-sound-done", req: d.req, drawn: false });
      toPage({ type: "tts-sound", drawn: false, on: soundOn });
      return;
    }
    if (!soundBtn) {
      soundBtn = icon(soundOn ? "soundOn" : "soundOff", soundOn ? t("Mute") : t("Unmute"), "soundbtn");
      soundBtn.addEventListener("click", function () {
        soundOn = !soundOn;
        if (!soundOn) toPage({ type: "tts-stop" });
        syncSoundBtn();
        toPage({ type: "tts-sound", drawn: true, on: soundOn });
      });
      // under all the shell draws: the page says where it goes, and a
      // question or the bar is never covered by it
      ui.insertBefore(soundBtn, ui.firstChild);
    }
    var f = frame.getBoundingClientRect();
    // inside the page, whatever it says
    var x0 = Math.min(Math.max(+r.x || 0, 0), f.width), y0 = Math.min(Math.max(+r.y || 0, 0), f.height);
    var x1 = Math.min(Math.max((+r.x || 0) + +r.w, x0), f.width), y1 = Math.min(Math.max((+r.y || 0) + +r.h, y0), f.height);
    soundBtn.style.left = f.left + x0 + "px";
    soundBtn.style.top = f.top + y0 + "px";
    soundBtn.style.width = x1 - x0 + "px";
    soundBtn.style.height = y1 - y0 + "px";
    soundBtn.style.display = x1 > x0 && y1 > y0 ? "" : "none";
    soundBtn.classList.toggle("light", r.tone === "light");
    soundBtn.classList.toggle("dark", r.tone === "dark");
    syncSoundBtn();
    if (d.req) toPage({ type: "tts-sound-done", req: d.req, drawn: true });
    toPage({ type: "tts-sound", drawn: true, on: soundOn });
  }
  function drawReading(state) {
    var on = state === "starting" || state === "speaking" || state === "paused";
    if (on && !readingBar) {
      var stop = button(t("Stop"));
      stop.addEventListener("click", function () { toPage({ type: "tts-stop" }); });
      readingBar = el("div", "reading", [el("span", "dot"), el("span", "what", [t("Reading aloud")]), stop]);
      readingBar.setAttribute("role", "status");
      ui.appendChild(readingBar);
      readingBar.getBoundingClientRect();
      readingBar.classList.add("in");
    } else if (!on && readingBar) {
      var gone = readingBar;
      readingBar = null;
      gone.classList.remove("in");
      setTimeout(function () { gone.remove(); }, 120);
    }
    if (readingBar) readingBar.classList.toggle("paused", state === "paused");
  }

  // -- dictation --------------------------------------------------------
  // the viewer's speech as text for the page. Asked once for each
  // artifact (kept here, at magpie's origin, until the viewer changes it
  // in Permissions), the microphone is opened here, never in the page;
  // while it is open, Listening and a Stop sit at the bottom. The
  // recording is cut at each pause into phrases, each sent to magpie with
  // the shell's token, and the page gets only their words: a guess while
  // a phrase goes on, the settled text once it ends.
  var GRANT = KEPT + ".dictation";
  var DMAX = 60 * 60 * 1000, PHRASE_MAX = 30000, QUIET = 800, GUESS_EVERY = 2500;
  var dict = null, dAsk = null, listenBar = null;
  function grantOf() {
    try { return localStorage.getItem(GRANT) || "prompt"; } catch (e) { return "prompt"; }
  }
  function setGrant(g) {
    try { if (g === "prompt") localStorage.removeItem(GRANT); else localStorage.setItem(GRANT, g); } catch (e) {}
    toPage({ type: "grants", grants: grantsOf() });
  }
  // the question: "granted", "denied", or "dismissed" when closed unanswered
  function askDictation() {
    if (dAsk) return dAsk.p;
    if (asking() || perms) return Promise.resolve("dismissed");
    var node = el("div", "pop save");
    node.setAttribute("role", "alertdialog");
    var q = el("div", "ask", [t("Let “{name}” take dictation?", { name: C.title || "" })]);
    q.id = "dict-q";
    node.setAttribute("aria-labelledby", "dict-q");
    var no = button(t("Don't allow")), yes = button(t("Allow"), "primary");
    node.appendChild(q);
    node.appendChild(el("div", "size", [t("It gets the words you say, never the sound.")]));
    node.appendChild(el("div", "acts", [no, yes]));
    var arm = armAsk([no, yes]);
    var timer = setTimeout(function () { mine.done("dismissed"); }, 60000);
    var mine = { node: node };
    mine.p = new Promise(function (res) {
      mine.done = function (a) {
        if (dAsk !== mine) return;
        dAsk = null;
        clearTimeout(timer);
        arm.end();
        node.classList.remove("in");
        setTimeout(function () { node.remove(); }, 120);
        if (a !== "dismissed") setGrant(a);
        res(a);
      };
    });
    dAsk = mine;
    no.addEventListener("click", function () { mine.done("denied"); });
    yes.addEventListener("click", function () { mine.done("granted"); });
    ui.appendChild(node);
    node.getBoundingClientRect();
    node.classList.add("in");
    return mine.p;
  }
  function dState(st, reason, message) {
    var m = { type: "dict-state", state: st };
    if (reason) m.reason = reason;
    if (message) m.message = message;
    toPage(m);
    drawListening(st);
  }
  function recType() {
    var c = ["audio/webm;codecs=opus", "audio/webm", "audio/ogg;codecs=opus", "audio/mp4"];
    for (var i = 0; i < c.length; i++) if (MediaRecorder.isTypeSupported && MediaRecorder.isTypeSupported(c[i])) return c[i];
    return "";
  }
  // a piece of recording to magpie: {text} or {error, message}
  function hear(s, blob) {
    var h = { "Content-Type": (blob.type || s.mime || "audio/webm").split(";")[0], "X-Magpie-Token": C.token, "X-Magpie-Version": String(C.pinned ? C.version : 0) };
    if (s.lang) h["X-Magpie-Language"] = s.lang;
    return fetch(C.api + "/dictation", { method: "POST", body: blob, headers: h, cache: "no-store" }).then(function (r) {
      return r.json().catch(function () { return {}; }).then(function (j) {
        if (r.ok && j && typeof j.text === "string") return { text: j.text.trim() };
        var e = (j && j.error) || {};
        var code = r.status === 429 ? "rate_limited" : { not_granted: 1, unavailable: 1, rate_limited: 1 }[e.code] ? e.code : "upstream_error";
        return { error: code, message: typeof e.message === "string" ? e.message : "" };
      });
    }, function () { return { error: "upstream_error", message: t("magpie can't be reached") }; });
  }
  function phrase(s) {
    var rec = new MediaRecorder(s.stream, s.mime ? { mimeType: s.mime } : undefined);
    var p = { rec: rec, chunks: [], at: Date.now(), voiced: !s.an, guessing: false, guessAt: 0 };
    rec.ondataavailable = function (e) { if (e.data && e.data.size) p.chunks.push(e.data); };
    rec.onstop = function () { if (p.stopped) p.stopped(); };
    rec.start(500);
    s.phrase = p;
  }
  // a phrase ends: the next starts at once (unless it was the last), and
  // its words go to the page in the order the phrases were said
  function cut(s, last) {
    var p = s.phrase;
    if (!p || p.cut) return Promise.resolve();
    p.cut = true;
    if (!last) phrase(s);
    return new Promise(function (res) {
      p.stopped = res;
      try { p.rec.stop(); } catch (e) { res(); }
    }).then(function () {
      if (!p.voiced || !p.chunks.length) return;
      var heard = hear(s, new Blob(p.chunks, { type: p.chunks[0].type || s.mime }));
      s.chain = s.chain.then(function () {
        return heard.then(function (a) {
          if (dict !== s) return;
          if (a.error) return endDict(s, a.error, a.message);
          toPage({ type: "dict-final", text: a.text });
        });
      });
      return s.chain;
    });
  }
  function guess(s, p) {
    p.guessing = true;
    p.guessAt = Date.now();
    hear(s, new Blob(p.chunks, { type: p.chunks[0].type || s.mime })).then(function (a) {
      p.guessing = false;
      if (dict === s && s.phrase === p && !p.cut && !a.error && a.text) toPage({ type: "dict-partial", text: a.text });
    });
  }
  var levels = null;
  function tick(s) {
    var now = Date.now(), p = s.phrase;
    if (!p || s.ending) return;
    if (now - s.began >= DMAX) return stopDict(s, "time_limit");
    if (s.an && s.ctx.state === "running") {
      if (!levels || levels.length !== s.an.fftSize) levels = new Float32Array(s.an.fftSize);
      s.an.getFloatTimeDomainData(levels);
      var sum = 0;
      for (var i = 0; i < levels.length; i++) sum += levels[i] * levels[i];
      var rms = Math.sqrt(sum / levels.length);
      // a voice stands out of the room's own level, which follows the quiet
      if (rms > Math.max(0.012, s.floor * 2.5)) { p.voiced = true; s.voiceAt = now; }
      else s.floor = s.floor ? s.floor * 0.95 + rms * 0.05 : rms;
    } else p.voiced = true;
    if (p.voiced && s.an && s.ctx.state === "running" && now - s.voiceAt >= QUIET && now - p.at >= 1000 || now - p.at >= PHRASE_MAX || !p.voiced && now - p.at >= 10000) {
      cut(s);
      return;
    }
    if (p.voiced && !p.guessing && p.chunks.length && now - p.at >= 1200 && now - p.guessAt >= GUESS_EVERY) guess(s, p);
  }
  function startDict(d) {
    if (dict) { if (!dict.ending && dict.stream) dState("listening"); return; }
    var lang = typeof d.language === "string" && /^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8}){0,4}$/.test(d.language) ? d.language : "";
    var s = { lang: lang, chain: Promise.resolve(), began: Date.now(), floor: 0, voiceAt: 0 };
    dict = s;
    dState("starting");
    if (!(navigator.mediaDevices && navigator.mediaDevices.getUserMedia) || typeof MediaRecorder !== "function") return endDict(s, "unavailable", "this browser can't record");
    var g = grantOf();
    (g === "prompt" ? askDictation() : Promise.resolve(g)).then(function (a) {
      if (dict !== s) return;
      if (a === "denied") return endDict(s, "not_granted", "the viewer doesn't let this artifact take dictation");
      if (a !== "granted") return endDict(s, "dismissed", "the viewer closed the question");
      return navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true } }).then(function (stream) {
        if (dict !== s) { stream.getTracks().forEach(function (k) { k.stop(); }); return; }
        s.stream = stream;
        s.mime = recType();
        var AC = window.AudioContext || window.webkitAudioContext;
        if (AC) {
          try {
            s.ctx = new AC();
            s.an = s.ctx.createAnalyser();
            s.an.fftSize = 1024;
            s.ctx.createMediaStreamSource(stream).connect(s.an);
            if (s.ctx.resume) s.ctx.resume().catch(function () {});
          } catch (e) { s.an = null; }
        }
        try { phrase(s); } catch (e) { return endDict(s, "upstream_error", "the microphone couldn't be recorded"); }
        stream.getTracks().forEach(function (k) { k.onended = function () { stopDict(s, "upstream_error"); }; });
        s.timer = setInterval(function () { tick(s); }, 100);
        dState("listening");
      }, function (e) {
        endDict(s, e && (e.name === "NotAllowedError" || e.name === "SecurityError") ? "not_granted" : "upstream_error", e && e.message || "");
      });
    });
  }
  // stop: the last phrase's words still go to the page, then idle
  function stopDict(s, reason) {
    if (!s || dict !== s || s.ending) return;
    s.ending = reason;
    if (!s.stream) return endDict(s, reason);
    clearInterval(s.timer);
    dState("finishing");
    cut(s, true).then(function () { return s.chain; }).then(function () { endDict(s, reason); });
  }
  function endDict(s, reason, message) {
    if (dict !== s) return;
    dict = null;
    clearInterval(s.timer);
    if (dAsk) dAsk.done("dismissed");
    if (s.phrase && !s.phrase.cut) try { s.phrase.rec.stop(); } catch (e) {}
    if (s.stream) s.stream.getTracks().forEach(function (k) { k.onended = null; k.stop(); });
    if (s.ctx && s.ctx.close) s.ctx.close().catch(function () {});
    dState("idle", reason, message);
  }
  document.addEventListener("visibilitychange", function () {
    if (document.visibilityState === "hidden" && dict) stopDict(dict, "hidden");
  });
  function drawListening(state) {
    var on = state === "listening" || state === "finishing";
    if (on && !listenBar) {
      var stop = button(t("Stop"));
      stop.addEventListener("click", function () { stopDict(dict, "viewer_stopped"); });
      listenBar = el("div", "reading listening", [el("span", "dot"), el("span", "what", [t("Listening")]), stop]);
      listenBar.setAttribute("role", "status");
      ui.appendChild(listenBar);
      listenBar.getBoundingClientRect();
      listenBar.classList.add("in");
    } else if (!on && listenBar) {
      var gone = listenBar;
      listenBar = null;
      gone.classList.remove("in");
      setTimeout(function () { gone.remove(); }, 120);
    }
    if (listenBar) listenBar.classList.toggle("paused", state === "finishing");
  }

  // -- MCP --------------------------------------------------------------
  // the page calls the tools of the MCP servers in magpie's Library that
  // its manifest names, and reads their resources and prompts when it says
  // so. Each server is asked about once for each artifact (kept here, like
  // dictation, until the viewer changes it in Permissions); the calls go to
  // magpie with the shell's token, which checks the manifest again.
  //
  // What is kept is what the viewer was told: which server or artifact, its
  // tools, its resources and prompts. It goes with every call, and magpie
  // runs nothing outside it, so a later version that says more under the
  // same name is asked about again.
  var MGRANT = KEPT + ".mcp:";
  var mAsk = null, mcalls = {}, mMan = Object.create(null);
  // {g: "granted", "some" (tools one by one) or "denied", kind, artifact,
  // tools, resources, prompts}, null when not asked about. old: a yes kept
  // from before, which was for the tools of a server in the Library.
  function mRecOf(server) {
    var v = null;
    try { v = localStorage.getItem(MGRANT + server); } catch (e) {}
    if (v === "denied") return { g: v };
    // <server>::<tool> was how one tool's yes was kept
    if (v === "granted") return server.indexOf("::") < 0 ? { g: v, old: true } : null;
    try { v = JSON.parse(v); } catch (e) { return null; }
    if (!v || v.g !== "granted" && v.g !== "some" && v.g !== "denied") return null;
    return Object.assign({ g: v.g }, mScope(v));
  }
  function setMRec(server, r) {
    try { if (!r) localStorage.removeItem(MGRANT + server); else localStorage.setItem(MGRANT + server, JSON.stringify(r)); } catch (e) {}
  }
  function mScope(m) {
    return { kind: m.kind === "artifact" ? "artifact" : "connector", artifact: String(m.kept || m.artifact || ""), tools: Array.isArray(m.tools) ? m.tools.slice() : [], resources: !!m.resources, prompts: !!m.prompts };
  }
  // whether what the viewer allowed, r, is of the server m names now
  function mSame(r, m) {
    var s = mScope(m);
    return r.old ? s.kind !== "artifact" : r.g !== "denied" && r.kind === s.kind && r.artifact === s.artifact;
  }
  // whether it is all that m says
  function mCovers(r, m) {
    if (!mSame(r, m) || m.resources && !r.resources || m.prompts && !r.prompts) return false;
    return !!r.old || mScope(m).tools.every(function (n) { return r.tools.indexOf(n) >= 0; });
  }
  function mStateOf(m) {
    var r = mRecOf(m.server);
    return !r ? "prompt" : r.g === "denied" ? "denied" : mCovers(r, m) ? "granted" : "prompt";
  }
  function setMGrant(m, g) {
    setMRec(m.server, g === "prompt" ? null : g === "denied" ? { g: g } : Object.assign({ g: "granted" }, mScope(m)));
  }
  // one more tool, beside what is allowed of the server already
  function setMTool(m, tool) {
    var r = mRecOf(m.server), s = mScope(m);
    var n = r && mSame(r, m) ? Object.assign({}, s, { tools: r.old ? s.tools : r.tools, resources: !!r.resources, prompts: !!r.prompts }) : Object.assign({}, s, { tools: [], resources: false, prompts: false });
    if (n.tools.indexOf(tool) < 0) n.tools.push(tool);
    setMRec(m.server, Object.assign({ g: mCovers(Object.assign({ g: "some" }, n), m) ? "granted" : "some" }, n));
  }
  // a server as the viewer is told of it: the name of one in the Library,
  // and an artifact by its title, since its name here is the page's word
  function mWord(m) {
    return m.kind === "artifact" ? t("the artifact “{title}”", { title: m.title || m.artifact }) : m.server;
  }
  // every decision kept for this artifact: what the page reads without asking
  function grantsOf() {
    var devs = {};
    DEV_CAPS.forEach(function (c) { devs[c] = devGrantOf(c); });
    var g = { dictation: grantOf(), files: fGrantOf(), comments: cGrantOf(), paste: pGrantOf(), devices: devs, mcp: {} };
    try {
      for (var i = 0; i < localStorage.length; i++) {
        var k = localStorage.key(i);
        if (!k || k.indexOf(MGRANT) !== 0) continue;
        var name = k.slice(MGRANT.length), r = mRecOf(name);
        if (r && r.g === "denied") g.mcp[name] = "denied";
        else if (r && (mMan[name] ? mCovers(r, mMan[name]) : r.g === "granted")) g.mcp[name] = "granted";
      }
    } catch (e) {}
    return g;
  }
  function mErr(code, message, more) {
    return { error: Object.assign({ code: code, message: message }, more || {}) };
  }
  // one request to magpie's MCP route: its JSON, an error included
  function mcpFetch(body, signal) {
    var b = Object.assign({ t: C.token, version: C.pinned ? C.version : 0 }, body);
    return fetch(C.api + "/mcp", { method: "POST", body: JSON.stringify(b), headers: { "Content-Type": "text/plain" }, cache: "no-store", signal: signal })
      .then(function (r) {
        return r.json().catch(function () { return mErr("upstream_error", "magpie answered " + r.status, { retryable: true }); });
      }, function (e) {
        if (signal && signal.aborted) return mErr("cancelled", "the call was cancelled");
        return mErr("upstream_error", t("magpie can't be reached"), { retryable: true });
      })
      .then(function (j) { return j || mErr("upstream_error", "magpie answered nothing", { retryable: true }); });
  }
  // the manifest's servers as the page sees them: one allowed as magpie
  // lists it, one not asked about yet from the manifest alone, one the
  // viewer said no to not at all
  function mcpList(only) {
    return mcpFetch({ op: "list" }).then(function (j) {
      if (j.error) return j;
      var on = {}, out = [], told = JSON.stringify(grantsOf().mcp);
      mMan = Object.create(null);
      (j.manifest || []).forEach(function (m) {
        mMan[m.server] = m;
        // a yes from before is held to what the page says from now on
        var r = mRecOf(m.server);
        if (r && r.old && mCovers(r, m)) setMGrant(m, "granted");
      });
      if (JSON.stringify(grantsOf().mcp) !== told) toPage({ type: "grants", grants: grantsOf() });
      (j.servers || []).forEach(function (x) { on[x.server] = x; });
      (j.manifest || []).forEach(function (m) {
        if (only != null && m.server !== only) return;
        var g = mStateOf(m);
        if (g === "granted" && on[m.server]) out.push(on[m.server]);
        else if (g === "prompt") out.push({ server: m.server, kind: mScope(m).kind, authStatus: "unknown", tools: (m.tools || []).map(function (n) { return { name: n, description: "" }; }) });
      });
      return { servers: out, manifest: j.manifest || [], connected: on, off: j.off, fileArgs: !!j.fileArgs };
    });
  }
  // the question, for one or more servers: "granted", "once", "denied", or
  // "dismissed" when closed unanswered or another question is open
  function askMCP(list, opts) {
    var tool = opts && opts.tool || "", key = JSON.stringify(list.map(function (m) { return [m.server, mScope(m)]; }));
    // a call that joins an open question takes its Allow or Don't allow;
    // Allow once was for the call that asked, and Always allow for the tool
    // it named, so this one asks itself
    var open = mAsk;
    if (open) return open.key === key ? open.p.then(function (a) { return a === "once" || a === "tool" && open.tool !== tool ? askMCP(list, opts) : a; }) : Promise.resolve("dismissed");
    if (asking() || perms) return Promise.resolve("dismissed");
    // the tool called is named first, and every tool in the line's title
    var tools = tool ? [tool] : [];
    list.forEach(function (m) { mScope(m).tools.forEach(function (n) { if (tools.indexOf(n) < 0) tools.push(n); }); });
    var lines = [];
    if (tools.length) {
      lines.push(el("div", "size", [t("It can run {tools} as you.", { tools: tools.slice(0, 6).join(", ") + (tools.length > 6 ? ", …" : "") })]));
      lines[0].title = tools.join(", ");
    }
    [["resources", "It can read all resources of {server}."], ["prompts", "It can get all prompts of {server}."]].forEach(function (o) {
      var of = list.filter(function (m) { return m[o[0]]; }).map(mWord).join(", ");
      if (of) lines[opts && opts.prim === o[0] ? "unshift" : "push"](el("div", "size", [t(o[1], { server: of })]));
    });
    var node = el("div", "pop save");
    node.setAttribute("role", "alertdialog");
    var q = el("div", "ask", [t("Let “{name}” use {server}?", { name: C.title || "", server: list.map(mWord).join(", ") })]);
    q.id = "mcp-q";
    node.setAttribute("aria-labelledby", "mcp-q");
    var no = button(t("Don't allow")), once = opts && opts.once ? button(t("Allow once")) : null;
    var alwaysTool = once && tool && list.length === 1 ? button(t("Always allow {tool}", { tool: tool })) : null;
    var yes = button(t("Allow"), "primary");
    node.appendChild(q);
    lines.forEach(function (l) { node.appendChild(l); });
    node.appendChild(el("div", "acts", [no, once, alwaysTool, yes]));
    var arm = armAsk([no, once, alwaysTool, yes].filter(Boolean));
    var timer = setTimeout(function () { mine.done("dismissed"); }, 60000);
    var mine = { node: node, key: key, tool: tool };
    mine.p = new Promise(function (res) {
      mine.done = function (a) {
        if (mAsk !== mine) return;
        mAsk = null;
        clearTimeout(timer);
        arm.end();
        node.classList.remove("in");
        setTimeout(function () { node.remove(); }, 120);
        if (a === "granted" || a === "denied") {
          list.forEach(function (m) { setMGrant(m, a); });
          toPage({ type: "grants", grants: grantsOf() });
        } else if (a === "tool") {
          setMTool(list[0], tool);
          toPage({ type: "grants", grants: grantsOf() });
        }
        res(a);
      };
    });
    mAsk = mine;
    no.addEventListener("click", function () { mine.done("denied"); });
    if (once) once.addEventListener("click", function () { mine.done("once"); });
    if (alwaysTool) alwaysTool.addEventListener("click", function () { mine.done("tool"); });
    yes.addEventListener("click", function () { mine.done("granted"); });
    ui.appendChild(node);
    node.getBoundingClientRect();
    node.classList.add("in");
    return mine.p;
  }
  // permissions.request: one question for every server named that is
  // connected and not asked about yet
  function mcpAskFor(servers) {
    return mcpList().then(function (j) {
      if (j.error) return;
      var want = (j.manifest || []).filter(function (m) {
        return (!servers || servers.indexOf(m.server) >= 0) && j.connected[m.server] && mStateOf(m) === "prompt";
      });
      if (want.length) return askMCP(want);
    });
  }
  // a call, a listing or a description for the page
  function mcpOp(d) {
    var done = function (j) {
      delete mcalls[d.req];
      toPage(j.error ? { type: "mcp-done", req: d.req, error: j.error } : { type: "mcp-done", req: d.req, result: j });
    };
    if (d.op === "list") {
      mcpList(d.server).then(function (j) { done(j.error ? j : (j.fileArgs ? { servers: j.servers, fileArgs: true } : { servers: j.servers })); });
      return;
    }
    // what a manifest calls the thing each of these reads
    var prim = { list_resources: "resources", read_resource: "resources", list_prompts: "prompts", get_prompt: "prompts" }[d.op] || "";
    if (d.op !== "call" && d.op !== "describe" && !prim) return done(mErr("bad_request", "no such MCP request"));
    var server = String(d.server || ""), rec = mRecOf(server), asked = false;
    var refused = function (why) { return mErr("not_in_manifest", why, { server: server }); };
    var no = function () { return refused("the viewer hasn't allowed " + server + " for this page"); };
    if (rec && rec.g === "denied" || d.op === "describe" && !rec) return done(no());
    var ac = new AbortController();
    mcalls[d.req] = ac;
    // what the viewer allows of the server, as {allowed}, or an error
    var ask = function () {
      asked = true;
      if (d.op === "describe") return Promise.resolve(no());
      if (!d.ask) return Promise.resolve(mErr("approval_required", "a watch never asks: call the tool once, or ask with permissions.request(\"mcp:" + server + "\")", { server: server }));
      return mcpList().then(function (j) {
        if (j.error) return j;
        var m = mMan[server];
        if (!m) return refused(server + " isn't in the page's manifest");
        // the question names what the page says it uses, nothing it says now
        if (prim ? !m[prim] : mScope(m).tools.indexOf(d.tool) < 0) return refused(prim ? "the page's manifest doesn't say it uses " + server + "'s " + prim + ": declare " + prim + ": true beside its tools" : server + "'s " + d.tool + " isn't in the page's manifest");
        // magpie's hub off runs no server: the page hears that, not a missing name
        if (!j.connected[server]) return mErr("server_not_connected", j.off || "no MCP server named " + server + " is in magpie's Library on this computer", { server: server });
        // answered while the list came, by another call's question
        var r = mRecOf(server);
        if (r && r.g === "denied") return no();
        if (r && !r.old && mSame(r, m) && (prim ? r[prim] : r.tools.indexOf(d.tool) >= 0)) return { allowed: mScope(r) };
        return askMCP([m], { once: true, tool: prim ? "" : d.tool, prim: prim }).then(function (a) {
          if (a === "granted" || a === "once" || a === "tool") return { allowed: mScope(m) };
          if (a === "denied") return refused("the viewer didn't allow " + server + " for this page");
          return mErr("upstream_error", "the viewer didn't answer", { server: server, retryable: true, retryAfterMs: 3000 });
        });
      });
    };
    var ready;
    if (!rec) ready = ask();
    else if (!rec.old) ready = Promise.resolve({ allowed: mScope(rec) });
    else ready = mcpList().then(function (j) { // a yes from before: mcpList says what it is for
      var r = mRecOf(server);
      return j.error ? j : r && !r.old && r.g !== "denied" ? { allowed: mScope(r) } : ask();
    });
    ready.then(function run(a) {
      if (a.error) return done(a);
      if (ac.signal.aborted) return done(mErr("cancelled", "the call was cancelled", { server: server }));
      var b = { op: d.op, server: server, tool: d.tool, allowed: a.allowed };
      if (d.op === "call") {
        b.input = d.input;
        b.watch = !!d.watch;
        b.files = fGrantOf() === "granted";
      } else if (prim) {
        if (d.uri) b.uri = String(d.uri);
        if (d.prompt) b.prompt = String(d.prompt);
        if (d.input !== undefined) b.input = d.input;
      }
      mcpFetch(b, ac.signal).then(function (j) {
        if (j && j.error && j.error.code === "auth_required") {
          flash(server + ": sign in under Library → MCP");
          return done(j);
        }
        // the version here says more than the viewer was told, and nothing
        // ran: ask about that
        if (j.error && j.error.code === "approval_required") {
          if (asked) return done(mErr("upstream_error", "the page changed while the viewer was asked", { server: server, retryable: true, retryAfterMs: 3000 }));
          return ask().then(run);
        }
        // magpie found a project file in the input ({$file: {path}}) the
        // viewer hasn't allowed, and ran nothing: ask, then call again
        if (d.op !== "call" || b.files || !j.error || j.error.code !== "files_consent_required") return done(j);
        if (!d.ask) return done(mErr("approval_required", "a watch never asks: read a project file, or call the tool once, to be allowed the folder", { server: server }));
        filesReady().then(function (fno) {
          if (fno) return done(mErr("not_in_manifest", (fno.error && fno.error.message) || "the viewer didn't allow reading project files", { server: server }));
          if (ac.signal.aborted) return done(mErr("cancelled", "the call was cancelled", { server: server }));
          b.files = true;
          mcpFetch(b, ac.signal).then(done);
        });
      });
    });
  }

  // -- files ------------------------------------------------------------
  // the page reads the files of the folder its version names, as
  // Claude's files capability reads a project's. The viewer is asked
  // once for each artifact (kept here, like dictation, until they change
  // it in Permissions); the calls go to magpie with the shell's token,
  // and a download is asked about here, file by file, like the page's own.
  var FGRANT = KEPT + ".files";
  var fAsk = null, fWhere = null, fCool = 0;
  function fGrantOf() {
    try { return localStorage.getItem(FGRANT) || "prompt"; } catch (e) { return "prompt"; }
  }
  function setFGrant(g) {
    try { if (g === "prompt") localStorage.removeItem(FGRANT); else localStorage.setItem(FGRANT, g); } catch (e) {}
  }
  function fErr(code, message, more) {
    return { error: Object.assign({ code: code, message: message }, more || {}) };
  }
  // one request to magpie's files route: the Response, or an error
  function filesFetch(body) {
    var b = Object.assign({ t: C.token, version: C.pinned ? C.version : 0 }, body);
    return fetch(C.api + "/files", { method: "POST", body: JSON.stringify(b), headers: { "Content-Type": "text/plain" }, cache: "no-store" })
      .then(function (r) {
        if (r.ok) return r;
        return r.json().catch(function () { return null; }).then(function (j) {
          return j && j.error ? { error: j.error } : fErr("unavailable", "magpie answered " + r.status);
        });
      }, function () { return fErr("unavailable", t("magpie can't be reached")); });
  }
  function filesJSON(body) {
    return filesFetch(body).then(function (r) {
      return r.error ? r : r.json().catch(function () { return fErr("unavailable", "magpie's answer can't be read"); });
    });
  }
  function where() {
    return fWhere || (fWhere = filesJSON({ op: "where" }).then(function (j) {
      if (j.error) fWhere = null;
      return j;
    }));
  }
  // the question: "granted", "denied", or "dismissed" when closed
  // unanswered or another question is open
  function askFiles() {
    if (fAsk) return fAsk.p;
    if (asking() || perms) return Promise.resolve("dismissed");
    var mine = {};
    fAsk = mine;
    mine.p = where().then(function (w) {
      if (fAsk !== mine) return "dismissed";
      if (w.error) { fAsk = null; return w; }
      var node = el("div", "pop save");
      node.setAttribute("role", "alertdialog");
      var q = el("div", "ask", [t("Let “{name}” read the files in {folder}?", { name: C.title || "", folder: w.name })]);
      q.id = "files-q";
      node.setAttribute("aria-labelledby", "files-q");
      var no = button(t("Don't allow")), yes = button(t("Allow"), "primary");
      var path = el("div", "size", [w.folder]);
      path.title = w.folder;
      node.appendChild(q);
      node.appendChild(path);
      node.appendChild(el("div", "acts", [no, yes]));
      var arm = armAsk([no, yes]);
      var timer = setTimeout(function () { mine.done("dismissed"); }, 60000);
      return new Promise(function (res) {
        mine.done = function (a) {
          if (fAsk !== mine) return;
          fAsk = null;
          clearTimeout(timer);
          arm.end();
          node.classList.remove("in");
          setTimeout(function () { node.remove(); }, 120);
          if (a !== "dismissed") {
            setFGrant(a);
            toPage({ type: "grants", grants: grantsOf() });
          } else fCool = Date.now() + 3000;
          res(a);
        };
        no.addEventListener("click", function () { mine.done("denied"); });
        yes.addEventListener("click", function () { mine.done("granted"); });
        ui.appendChild(node);
        node.getBoundingClientRect();
        node.classList.add("in");
      });
    });
    // Escape before the question shows
    mine.done = function () { if (fAsk === mine) { fAsk = null; fCool = Date.now() + 3000; } };
    return mine.p;
  }
  // allowed, or why not
  function filesReady() {
    var g = fGrantOf();
    if (g === "granted") return Promise.resolve(null);
    if (g === "denied") return Promise.resolve(fErr("not_granted", "the viewer didn't allow this page to read the files"));
    if (Date.now() < fCool) return Promise.resolve(fErr("rate_limited", "the viewer just closed the question", { retryAfterMs: fCool - Date.now() }));
    return askFiles().then(function (a) {
      if (a && a.error) return a;
      if (a === "granted") return null;
      if (a === "denied") return fErr("not_granted", "the viewer didn't allow this page to read the files");
      return fErr("rate_limited", "the viewer didn't answer, or another question is open", { retryAfterMs: 3000 });
    });
  }
  function filesOp(d) {
    var done = function (j) { toPage(j.error ? { type: "files-done", req: d.req, error: j.error } : { type: "files-done", req: d.req, result: j }); };
    if (d.op !== "list" && d.op !== "read" && d.op !== "download") return done(fErr("bad_request", "no such files request"));
    filesReady().then(function (no) {
      if (no) return done(no);
      if (d.op === "list") return filesJSON({ op: "list", path: d.path, recursive: !!d.recursive, cursor: d.cursor }).then(done);
      if (d.op === "read") {
        return filesFetch({ op: "read", path: d.path, offset: d.offset, length: d.length }).then(function (r) {
          if (r.error) return done(r);
          var size = Number(r.headers.get("X-Magpie-Size")), rev = r.headers.get("X-Magpie-Revision") || "";
          return r.arrayBuffer().then(function (b) { done({ bytes: b, size: size, revision: rev }); }, function () { done(fErr("changed", "the file couldn't be read whole")); });
        });
      }
      if (asking() || perms) return done(fErr("rate_limited", "the viewer is being asked something else", { retryAfterMs: 3000 }));
      return filesJSON({ op: "stat", path: d.path }).then(function (st) {
        if (st.error) return done(st);
        if (asking() || perms) return done(fErr("rate_limited", "the viewer is being asked something else", { retryAfterMs: 3000 }));
        return confirmSave(st.name, st.size).then(function (ok) {
          if (!ok) return done(fErr("declined", "the viewer didn't save it"));
          return filesFetch({ op: "save", path: d.path, revision: st.revision }).then(function (r) {
            if (r.error) return done(r);
            return r.blob().then(function (b) {
              hand(b, st.name);
              done({ status: "saved" });
            }, function () { done(fErr("changed", "the file changed while it was saved")); });
          });
        });
      });
    });
  }
  // permissions.request
  function filesAskFor() {
    return fGrantOf() === "prompt" ? askFiles() : Promise.resolve();
  }

  // -- comments the page writes -----------------------------------------
  // a page declaring comments in full writes them as the viewer: it is
  // asked once for each artifact (kept here, like files, until the
  // viewer changes it in Permissions), and the write goes to magpie with
  // the shell's token; the page's own token writes nothing
  var CGRANT = KEPT + ".comments";
  var cAsk = null, cCool = 0;
  function cGrantOf() {
    try { return localStorage.getItem(CGRANT) || "prompt"; } catch (e) { return "prompt"; }
  }
  function setCGrant(g) {
    try { if (g === "prompt") localStorage.removeItem(CGRANT); else localStorage.setItem(CGRANT, g); } catch (e) {}
  }
  // the question: "granted", "denied", or "dismissed" when closed
  // unanswered or another question is open
  function askComments() {
    if (cAsk) return cAsk.p;
    if (asking() || perms) return Promise.resolve("dismissed");
    var mine = {};
    cAsk = mine;
    var node = el("div", "pop save");
    node.setAttribute("role", "alertdialog");
    var q = el("div", "ask", [t("Let “{name}” comment as you?", { name: C.title || "" })]);
    q.id = "comments-q";
    node.setAttribute("aria-labelledby", "comments-q");
    var no = button(t("Don't allow")), yes = button(t("Allow"), "primary");
    node.appendChild(q);
    node.appendChild(el("div", "acts", [no, yes]));
    var arm = armAsk([no, yes]);
    var timer = setTimeout(function () { mine.done("dismissed"); }, 60000);
    mine.p = new Promise(function (res) {
      mine.done = function (a) {
        if (cAsk !== mine) return;
        cAsk = null;
        clearTimeout(timer);
        arm.end();
        node.classList.remove("in");
        setTimeout(function () { node.remove(); }, 120);
        if (a !== "dismissed") {
          setCGrant(a);
          toPage({ type: "grants", grants: grantsOf() });
        } else cCool = Date.now() + 3000;
        res(a);
      };
    });
    no.addEventListener("click", function () { mine.done("denied"); });
    yes.addEventListener("click", function () { mine.done("granted"); });
    ui.appendChild(node);
    node.getBoundingClientRect();
    node.classList.add("in");
    return mine.p;
  }
  var CWRITES = { create: ["anchor", "label", "text", "version"], reply: ["thread", "text", "version"], resolve: ["thread", "resolved"], "delete": ["thread"] };
  function commentOp(d) {
    var done = function (m) { m.type = "comment-done"; m.req = d.req; toPage(m); };
    var fields = Object.prototype.hasOwnProperty.call(CWRITES, d.op) ? CWRITES[d.op] : null;
    if (!fields) return done({ error: { code: "invalid", message: "no such comments call" } });
    var g = cGrantOf();
    var ready = g === "granted" ? Promise.resolve(g)
      : g === "denied" ? Promise.resolve("denied")
      : Date.now() < cCool ? Promise.resolve("dismissed")
      : askComments();
    ready.then(function (a) {
      if (a !== "granted") return done({ error: { code: "consent_required", message: a === "denied" ? "the viewer didn't allow this page to comment as them" : "the viewer didn't answer, or another question is open" } });
      // what the call names, and nothing else: never a send to the agent
      var body = {}, b = d.body || {};
      fields.forEach(function (k) { if (b[k] !== undefined) body[k] = b[k]; });
      return api(d.op, body).then(function (j) {
        done({ result: j });
        load();
      }, function (e) { done({ error: { code: e.code || "unavailable", message: e.message } }); });
    });
  }

  // -- paste, browser devices, network & ui shell bridge ----------------
  var DEV_NAMES = {
    camera: "Camera", microphone: "Microphone", geolocation: "Location",
    midi: "MIDI", motion: "Motion sensors", screenshare: "Screen share", speech: "Speech recognition"
  };
  var pAsk = null, pCool = 0, devAsk = null, devCool = 0;
  var hwPill = null, pageHasDesktop = false, uiHello = false;
  function drawHWPill() {
    // what the frame was handed, not what the page says it uses: a page
    // that leaves its camera out of its hello has it all the same
    var active = activeDelegated.slice();
    if (!active.length) {
      if (hwPill) { hwPill.remove(); hwPill = null; }
      return;
    }
    var labels = active.map(function (c) { return t(DEV_NAMES[c] || c); }).join(" · ");
    if (!hwPill) {
      hwPill = el("button", "hw-pill", [el("span", "dot"), el("span", "hw-lbl")]);
      hwPill.type = "button";
      hwPill.addEventListener("click", function () {
        if (!perms) openPerms(0, { devices: [], dictation: false, comments: false, files: false, mcp: false });
      });
      ui.appendChild(hwPill);
    }
    hwPill.querySelector(".hw-lbl").textContent = labels;
    hwPill.title = t("Permissions") + ": " + labels;
  }
  drawHWPill(); // there before the page says anything, or if it never does
  function askPaste() {
    if (pAsk) return pAsk.p;
    if (asking() || perms) return Promise.resolve("dismissed");
    var mine = {};
    pAsk = mine;
    var node = el("div", "pop save");
    node.setAttribute("role", "alertdialog");
    var q = el("div", "ask", [t("Let “{name}” read your clipboard?", { name: C.title || "" })]);
    q.id = "paste-q";
    node.setAttribute("aria-labelledby", "paste-q");
    var no = button(t("Don't allow")), yes = button(t("Allow"), "primary");
    node.appendChild(q);
    node.appendChild(el("div", "acts", [no, yes]));
    var arm = armAsk([no, yes]);
    var timer = setTimeout(function () { mine.done("dismissed"); }, 60000);
    mine.p = new Promise(function (res) {
      mine.done = function (a) {
        if (pAsk !== mine) return;
        pAsk = null;
        clearTimeout(timer);
        arm.end();
        node.classList.remove("in");
        setTimeout(function () { node.remove(); }, 120);
        if (a !== "dismissed") {
          setPGrant(a);
          toPage({ type: "grants", grants: grantsOf() });
        } else pCool = Date.now() + 3000;
        res(a);
      };
    });
    no.addEventListener("click", function () { mine.done("denied"); });
    yes.addEventListener("click", function () { mine.done("granted"); });
    ui.appendChild(node);
    node.getBoundingClientRect();
    node.classList.add("in");
    return mine.p;
  }
  // whether the page may read the clipboard: the viewer's answer, asked for
  // when there is none yet
  function pasteAllowed() {
    var g = pGrantOf();
    return g === "granted" ? Promise.resolve("granted")
      : g === "denied" ? Promise.resolve("denied")
      : Date.now() < pCool ? Promise.resolve("dismissed")
      : askPaste();
  }
  function pasteOp(d) {
    var done = function (m) { m.type = "paste-done"; m.req = d.req; toPage(m); };
    pasteAllowed().then(function (a) {
      if (a !== "granted") {
        return done({ error: { code: "not_granted", message: a === "denied" ? "the viewer did not allow clipboard access" : "the viewer did not answer" } });
      }
      // allowed is not at any time: a page reads what the viewer copied
      // when they click for it, not whatever they copy while it is open
      var ua = navigator.userActivation;
      if (ua && !ua.isActive) return done({ error: { code: "not_granted", message: "the clipboard is read when the viewer clicks: call paste.read() from the click" } });
      var cb = navigator.clipboard;
      if (!cb) return done({ error: { code: "unavailable", message: "clipboard API unavailable" } });
      var readAll = typeof cb.read === "function"
        ? cb.read().then(function (items) {
            var out = {}, work = [];
            (items || []).forEach(function (it) {
              var types = it && it.types ? it.types : [];
              if (out.text === undefined && types.indexOf("text/plain") >= 0) {
                work.push(it.getType("text/plain").then(function (b) { return b.text(); }).then(function (s) { if (s) out.text = s; }, function () {}));
              }
              var imgType = types.find(function (ty) { return ty.indexOf("image/") === 0; });
              if (!out.image && imgType) {
                work.push(it.getType(imgType).then(function (b) {
                  return b.arrayBuffer().then(function (buf) { out.image = { bytes: buf, type: b.type || imgType }; });
                }, function () {}));
              }
            });
            return Promise.all(work).then(function () { return out; });
          })
        : Promise.reject(new Error("no read"));
      readAll.catch(function () {
        if (typeof cb.readText !== "function") throw { code: "unavailable", message: "clipboard read unavailable" };
        return cb.readText().then(function (s) { return s ? { text: s } : {}; });
      }).then(function (res) {
        if (!res || (res.text === undefined && !res.image)) {
          return done({ error: { code: "empty", message: "nothing to paste" } });
        }
        done({ result: res });
      }, function (e) {
        var code = e && e.code ? e.code : (e && e.name === "NotAllowedError" ? "not_granted" : "unavailable");
        done({ error: { code: code, message: (e && e.message) || "could not read clipboard" } });
      });
    });
  }
  function askDevice(cap) {
    if (devAsk) return devAsk.p;
    if (asking() || perms) return Promise.resolve("dismissed");
    var mine = {};
    devAsk = mine;
    var node = el("div", "pop save");
    node.setAttribute("role", "alertdialog");
    var q = el("div", "ask", [t("Let “{name}” use {device}?", { name: C.title || "", device: t(DEV_NAMES[cap] || cap) })]);
    q.id = "dev-q";
    node.setAttribute("aria-labelledby", "dev-q");
    var no = button(t("Don't allow")), yes = button(t("Allow"), "primary");
    node.appendChild(q);
    node.appendChild(el("div", "acts", [no, yes]));
    var arm = armAsk([no, yes]);
    var timer = setTimeout(function () { mine.done("dismissed"); }, 60000);
    mine.p = new Promise(function (res) {
      mine.done = function (a) {
        if (devAsk !== mine) return;
        devAsk = null;
        clearTimeout(timer);
        arm.end();
        node.classList.remove("in");
        setTimeout(function () { node.remove(); }, 120);
        if (a !== "dismissed") setDevGrant(cap, a);
        else devCool = Date.now() + 3000;
        res(a);
      };
    });
    no.addEventListener("click", function () { mine.done("denied"); });
    yes.addEventListener("click", function () { mine.done("granted"); });
    ui.appendChild(node);
    node.getBoundingClientRect();
    node.classList.add("in");
    return mine.p;
  }
  function devAskFor(list) {
    var want = list.filter(function (c) { return DEV_CAPS.indexOf(c) >= 0 && devGrantOf(c) === "prompt"; });
    if (!want.length || Date.now() < devCool) return Promise.resolve(false);
    var grantedAny = false, closed = false;
    return want.reduce(function (p, cap) {
      return p.then(function () {
        // a device named twice isn't asked for again over the answer it
        // got, nor anything more once the viewer closed a question
        if (closed || devGrantOf(cap) !== "prompt") return;
        return askDevice(cap).then(function (a) {
          if (a === "granted") grantedAny = true;
          else if (a === "dismissed") closed = true;
        });
      });
    }, Promise.resolve()).then(function () { return grantedAny; });
  }
  function sendUIState() {
    if (!uiHello) return;
    var openCount = threads.filter(function (th) { return isHere(th) && !th.resolved; }).length;
    toPage({
      type: "ui-state",
      share: { action: "copy", access: "private", label: t("Share"), open: false },
      comment: {
        label: t("Comments"),
        open: mode || !!drawer,
        mode: mode,
        list: !!drawer,
        covers: !!drawer,
        count: openCount,
        badge: openCount > 0 ? String(openCount) : undefined,
        menu: { label: t("Comments"), open: !!drawer }
      },
      people: {
        label: t("People"),
        open: false,
        total: 1,
        faces: [{ initials: t("You").slice(0, 1).toUpperCase(), color: "#0a84ff" }]
      }
    });
  }
  function handleUIAction(d) {
    if (d.kind === "comment") {
      if (d.popupAt !== undefined) {
        if (d.popupAt && typeof d.popupAt === "object") {
          var fr = frame.getBoundingClientRect();
          var ax = fr.left + (Number(d.popupAt.x) || 0);
          var ay = fr.top + (Number(d.popupAt.y) || 0);
          uiAvoidRect = {
            left: ax,
            top: ay,
            right: ax + Math.max(0, Number(d.popupAt.width) || 0),
            bottom: ay + Math.max(0, Number(d.popupAt.height) || 0),
          };
        } else {
          uiAvoidRect = null;
        }
      }
      if (d.menu !== undefined) {
        if (d.menu) openDrawer(); else closeDrawer();
      } else if (d.list !== undefined) {
        if (d.list) openDrawer(); else closeDrawer();
      } else if (d.open !== undefined) {
        setMode(!!d.open);
      }
      sendUIState();
      return;
    }
    if (d.kind === "share") {
      var u = location.href;
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(u).catch(function () {});
      }
      flash(t("Link copied"));
      sendUIState();
    }
  }

  // -- call (full-duplex voice session host bridge) ---------------------
  var callSess = null, callBar = null, callAudio = null, callWhy = null, callWhyT = 0;
  var callWS = null, callPlayCtx = null, callPlayNodes = [], callNextPlayAt = 0;
  var callMicCtx = null, callMicStream = null, callMicProc = null, callWorkletURL = null;
  // The call's microphone is the shell's, as dictation's is: the page gets
  // the words, never the sound. It opens only for a viewer who said so, once
  // for each artifact, with an answer of its own: a device's would hand the
  // page's frame the microphone itself.
  var CALLGRANT = KEPT + ".call";
  var callAsk = null, callCool = 0;
  function callGrantOf() { try { return localStorage.getItem(CALLGRANT) || "prompt"; } catch (e) { return "prompt"; } }
  function setCallGrant(g) {
    try { if (g === "prompt") localStorage.removeItem(CALLGRANT); else localStorage.setItem(CALLGRANT, g); } catch (e) {}
    if (g !== "granted" && callSess) {
      callSess.mic = false;
      stopCallMic();
      drawCallBar();
    }
  }
  function askCallMic() {
    if (callAsk) return callAsk.p;
    if (asking() || perms) return Promise.resolve("dismissed");
    var mine = {};
    callAsk = mine;
    var node = el("div", "pop save");
    node.setAttribute("role", "alertdialog");
    var q = el("div", "ask", [t("Let “{name}” use {device}?", { name: C.title || "", device: t("Microphone") })]);
    q.id = "call-q";
    node.setAttribute("aria-labelledby", "call-q");
    var no = button(t("Don't allow")), yes = button(t("Allow"), "primary");
    node.appendChild(q);
    node.appendChild(el("div", "size", [t("It gets the words you say, never the sound.")]));
    node.appendChild(el("div", "acts", [no, yes]));
    var arm = armAsk([no, yes]);
    var timer = setTimeout(function () { mine.done("dismissed"); }, 60000);
    mine.p = new Promise(function (res) {
      mine.done = function (a) {
        if (callAsk !== mine) return;
        callAsk = null;
        clearTimeout(timer);
        arm.end();
        node.classList.remove("in");
        setTimeout(function () { node.remove(); }, 120);
        if (a !== "dismissed") setCallGrant(a);
        else callCool = Date.now() + 3000;
        res(a);
      };
    });
    no.addEventListener("click", function () { mine.done("denied"); });
    yes.addEventListener("click", function () { mine.done("granted"); });
    ui.appendChild(node);
    node.getBoundingClientRect();
    node.classList.add("in");
    return mine.p;
  }
  // the call's microphone, if the viewer lets it: without it the call goes
  // on by text, shown muted. click: the viewer pressed Unmute, which asks
  // again after a no; a page that starts call after call asks no faster
  // than any other question
  function callMic(cs, click) {
    var g = callGrantOf();
    if (g === "denied" && !click || g === "prompt" && !click && Date.now() < callCool) return;
    (g === "granted" ? Promise.resolve(g) : askCallMic()).then(function (a) {
      if (a === "granted" && callSess === cs && callWS && !cs.mic) startCallMic(cs);
    });
  }
  // silent: the page's mute, the viewer's, or no microphone in a live call.
  // The viewer's is theirs: the page can't take it back
  function callMuted(cs) { return !!(cs.muted || cs.viewerMuted || cs.realtime && !cs.mic); }
  // what the page may set of a call it starts; the rest is the shell's
  var CALL_OPTS = ["prompt", "opening", "voice", "language", "speed", "model", "replies", "tools", "noTools", "history", "timeZone", "redial"];
  function callAPI(body) {
    return fetch(C.api + "/call", {
      method: "POST",
      body: JSON.stringify(Object.assign({}, body, { t: C.token, version: C.pinned ? C.version : shown })),
      headers: { "Content-Type": "text/plain" },
      cache: "no-store"
    }).then(function (r) {
      return r.json().catch(function () { return { error: { code: "unavailable", message: "status " + r.status } }; });
    });
  }
  function emitCallEv(ev) { toPage({ type: "call-ev", ev: ev }); }
  function stopCallAudio() {
    if (callAudio) { try { callAudio.pause(); } catch (e) {} callAudio = null; }
    if (callPlayNodes.length) {
      callPlayNodes.forEach(function (src) { try { src.stop(); } catch (e) {} });
      callPlayNodes = [];
    }
    if (callPlayCtx) callNextPlayAt = callPlayCtx.currentTime;
  }
  function stopCallMic() {
    if (callMicProc) { try { callMicProc.disconnect(); } catch (e) {} callMicProc = null; }
    if (callWorkletURL) { try { URL.revokeObjectURL(callWorkletURL); } catch (e) {} callWorkletURL = null; }
    if (callMicStream) { try { callMicStream.getTracks().forEach(function (tr) { tr.stop(); }); } catch (e) {} callMicStream = null; }
    if (callMicCtx) { try { callMicCtx.close(); } catch (e) {} callMicCtx = null; }
  }
  function stopCallRealtime() {
    stopCallMic();
    if (callWS) {
      try { callWS.onclose = null; callWS.close(); } catch (e) {}
      callWS = null;
    }
  }
  function callWSSend(msg) {
    if (!callWS || callWS.readyState !== 1) return false;
    try { callWS.send(JSON.stringify(msg)); return true; } catch (e) { return false; }
  }
  function playPCM16Chunk(b64, sampleRate) {
    var AC = window.AudioContext || window.webkitAudioContext;
    if (!AC || !b64) return;
    try {
      if (!callPlayCtx || callPlayCtx.state === "closed") {
        callPlayCtx = new AC();
        callNextPlayAt = callPlayCtx.currentTime;
      }
      if (callPlayCtx.state === "suspended") callPlayCtx.resume().catch(function () {});
      var bin = atob(b64);
      var n = bin.length >> 1;
      if (!n) return;
      var buf = callPlayCtx.createBuffer(1, n, sampleRate || 24000);
      var ch = buf.getChannelData(0);
      for (var i = 0; i < n; i++) {
        var lo = bin.charCodeAt(i * 2), hi = bin.charCodeAt(i * 2 + 1);
        var s = (hi << 8) | lo;
        if (s >= 0x8000) s -= 0x10000;
        ch[i] = s / 32768;
      }
      var src = callPlayCtx.createBufferSource();
      src.buffer = buf;
      src.playbackRate.value = (callSess && callSess.speed) || 1;
      src.connect(callPlayCtx.destination);
      var at = Math.max(callPlayCtx.currentTime, callNextPlayAt);
      src.start(at);
      callNextPlayAt = at + buf.duration / (src.playbackRate.value || 1);
      callPlayNodes.push(src);
      src.onended = function () {
        var idx = callPlayNodes.indexOf(src);
        if (idx >= 0) callPlayNodes.splice(idx, 1);
      };
    } catch (e) {}
  }
  function sendPCM16Samples(inp, inRate) {
    if (!callSess || callMuted(callSess) || !callWS || callWS.readyState !== 1) return;
    var outRate = callSess.micRate || 24000; // what the model listens at
    var ratio = (inRate || 48000) / outRate;
    var outLen = Math.max(1, Math.floor(inp.length / ratio));
    var bytes = new Uint8Array(outLen * 2);
    for (var i = 0; i < outLen; i++) {
      var sample = Math.max(-1, Math.min(1, inp[Math.min(inp.length - 1, Math.floor(i * ratio))]));
      var v = sample < 0 ? Math.round(sample * 0x8000) : Math.round(sample * 0x7fff);
      bytes[i * 2] = v & 0xff;
      bytes[i * 2 + 1] = (v >> 8) & 0xff;
    }
    var bin = "";
    for (var j = 0; j < bytes.length; j += 0x4000) bin += String.fromCharCode.apply(null, bytes.subarray(j, j + 0x4000));
    callWSSend({ type: "audio", data: btoa(bin) });
  }
  function attachScriptMic(src) {
    var proc = callMicCtx.createScriptProcessor(4096, 1, 1);
    callMicProc = proc;
    var inRate = callMicCtx.sampleRate || 48000;
    proc.onaudioprocess = function (ev) { sendPCM16Samples(ev.inputBuffer.getChannelData(0), inRate); };
    src.connect(proc);
    proc.connect(callMicCtx.destination);
  }
  function startCallMic(cs) {
    var AC = window.AudioContext || window.webkitAudioContext;
    if (!AC || !navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) return callMicTrouble("unavailable", "this browser can't use a microphone");
    if (cs.opening) return;
    cs.opening = true;
    navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true } }).then(function (stream) {
      cs.opening = false;
      // the call it was opened for ended, or the viewer took it back
      if (callSess !== cs || !callWS || callGrantOf() !== "granted") {
        stream.getTracks().forEach(function (tr) { tr.stop(); });
        return;
      }
      callMicStream = stream;
      cs.mic = true;
      if (cs.deaf) { // it didn't open before, and does now
        if (cs.told === cs.deaf) { cs.told = ""; drawCallWhy(""); }
        cs.deaf = "";
      }
      drawCallBar();
      stream.getTracks().forEach(function (tr) {
        tr.onended = function () { if (callMicStream === stream) callMicTrouble("upstream_error", "the microphone stopped"); };
      });
      callMicCtx = new AC();
      var src = callMicCtx.createMediaStreamSource(stream);
      var inRate = callMicCtx.sampleRate || 48000;
      if (callMicCtx.audioWorklet && typeof AudioWorkletNode === "function" && typeof Blob === "function" && typeof URL === "function" && URL.createObjectURL) {
        var workletCode = "class MagpiePCMProc extends AudioWorkletProcessor{constructor(){super();this._buf=[];this._len=0;}process(inputs){var ch=inputs[0]&&inputs[0][0];if(ch&&ch.length){this._buf.push(new Float32Array(ch));this._len+=ch.length;if(this._len>=2048){var out=new Float32Array(this._len),off=0;for(var i=0;i<this._buf.length;i++){out.set(this._buf[i],off);off+=this._buf[i].length;}this._buf=[];this._len=0;this.port.postMessage(out,[out.buffer]);}}return true;}}registerProcessor('magpie-pcm',MagpiePCMProc);";
        try {
          callWorkletURL = URL.createObjectURL(new Blob([workletCode], { type: "application/javascript" }));
          callMicCtx.audioWorklet.addModule(callWorkletURL).then(function () {
            if (callMicStream !== stream || !callWS) return;
            var node = new AudioWorkletNode(callMicCtx, "magpie-pcm");
            callMicProc = node;
            node.port.onmessage = function (ev) { if (ev.data) sendPCM16Samples(ev.data, inRate); };
            src.connect(node);
          }, function () {
            if (callMicStream === stream && callWS) attachScriptMic(src);
          });
          return;
        } catch (e) {}
      }
      attachScriptMic(src);
    }).catch(function (e) {
      cs.opening = false;
      if (callSess !== cs || !callWS || callGrantOf() !== "granted") return;
      var name = e && e.name, no = name === "NotAllowedError" || name === "SecurityError";
      callMicTrouble(no ? "not_granted" : "upstream_error", no ? "the microphone isn't allowed" : name === "NotFoundError" ? "no microphone was found" : "the microphone didn't open", e && e.message);
    });
  }
  // the call goes on without it: the model still speaks, and is typed to.
  // Unmute tries again, and is told again
  function callMicTrouble(code, why, more) {
    callSess.mic = false;
    callSess.told = "";
    stopCallMic();
    emitCallEv({ type: "error", code: code, message: why + (more ? ": " + more : "") });
    callDeaf(why);
  }
  function openCallRealtimeWS(wsPath, callId) {
    if (typeof WebSocket !== "function") return callVoiceGone("the voice model didn't connect");
    var proto = location.protocol === "https:" ? "wss://" : "ws://";
    var url = proto + location.host + wsPath + "?t=" + encodeURIComponent(C.token) + "&callId=" + encodeURIComponent(callId);
    var ws, last = null; // the error it said last, when nothing came after it
    try { ws = new WebSocket(url); } catch (e) { return callVoiceGone("the voice model didn't connect"); }
    callWS = ws;
    ws.onopen = function () {
      if (callWS !== ws || !callSess) { try { ws.close(); } catch (e) {} return; }
      callSess.realtime = true;
      callMic(callSess, false);
      drawCallBar();
    };
    ws.onmessage = function (ev) {
      if (callWS !== ws || !callSess) return;
      var m;
      try { m = JSON.parse(ev.data); } catch (e) { return; }
      last = m.type === "error" ? m : null;
      if (CALL_ANSWERS.indexOf(m.type) >= 0 && !callSess.answering) {
        // what was typed before this answer began is answered; what comes
        // while it is spoken isn't yet
        callSess.answering = true;
        callSess.asked = [];
      }
      switch (m.type) {
        case "state":
          if (m.state === "listening") callSess.answering = false;
          if (m.state) setCallState(m.state);
          break;
        case "interrupt":
          stopCallAudio();
          break;
        case "audio":
          playPCM16Chunk(m.data, m.sampleRate);
          break;
        case "user":
          if (m.text) emitCallEv({ type: "user", text: m.text });
          break;
        case "replyDelta":
          if (m.text) emitCallEv({ type: "replyText", text: m.text, delta: m.delta || "" });
          break;
        case "word":
          if (m.word) emitCallEv({ type: "word", word: m.word });
          break;
        case "reply":
          if (m.text) emitCallEv({ type: "reply", text: m.text });
          break;
        case "tool":
          emitCallEv({ type: "tool", id: m.id, name: m.name, input: m.input || {} });
          break;
        case "closing":
          if (callSess) callSess.closingNotified = true;
          emitCallEv({ type: "closing", reason: m.reason || "time_limit", remainingMs: m.remainingMs | 0 });
          break;
        case "error":
          // magpie won't send it on: it isn't tried another way
          if (m.code === "not_granted") callSess.asked = [];
          if (m.unanswered) callTrouble(m, false, callSaid(m.message));
          else emitCallEv({ type: "error", code: m.code || "upstream_error", message: m.message || "realtime error" });
          break;
      }
    };
    ws.onclose = function () {
      if (callWS !== ws) return;
      callWS = null;
      if (!callSess) return;
      if (last && last.message) callVoiceGone(last.message, last.code);
      else callVoiceGone(callSess.realtime ? "the voice connection ended" : "the voice model didn't connect");
    };
  }
  // the call goes on in typed turns: the page is told why with the switch
  function callVoiceGone(why, code) {
    callSess.realtime = false;
    // nothing listens to the microphone any more
    callSess.mic = false;
    stopCallMic();
    if (callAsk) callAsk.done("dismissed");
    emitCallEv({ type: "switch", mode: "pipeline", code: code || "upstream_error", message: why });
    callDeaf(why);
    askCallAgain();
  }
  function drawCallWhy(text) {
    clearTimeout(callWhyT);
    if (callWhy) { callWhy.remove(); callWhy = null; }
    if (!text) return;
    callWhy = el("div", "call-why noev", [text]);
    callWhy.setAttribute("role", "status");
    ui.appendChild(callWhy);
    callWhyT = setTimeout(function () { drawCallWhy(""); }, 12000);
  }
  // why a reply isn't there, or isn't heard (voice): the page is told each
  // time (onError), the viewer over the bar when it isn't what they were
  // told last
  function callTrouble(e, voice, shown) {
    if (!callSess || !e) return;
    var why = String(e.message || e.code || "").slice(0, 500);
    emitCallEv({ type: "error", code: e.code || "unavailable", message: why });
    if (voice) callSess.noVoice = shown || why;
    tellCallWhy(why, voice ? t("No voice: {why}", { why: shown || why }) : shown || why);
  }
  function tellCallWhy(why, text) {
    if (callSess.told === why) return;
    callSess.told = why;
    drawCallWhy(text);
  }
  // magpie's own words in the viewer's language, the vendor's code as it is.
  // Of a model OpenAI has ended (endedSaid in speech_pick.go): what to do,
  // without OpenAI's answer.
  function callSaid(why) {
    var ended = /^OpenAI ended (\S+) on (\d{4}-\d\d-\d\d)\. (?:(Pick another)|magpie has no other) /.exec(why || "");
    if (ended) {
      return t(ended[3] ? "OpenAI ended {model} on {date}. Pick another model in Settings." : "OpenAI ended {model} on {date}. Add another provider, such as Gemini or DeepSeek.", { model: ended[1], date: ended[2] });
    }
    var m = /^(.*)( \([\w-]+\))$/.exec(why || "");
    return m ? t(m[1]) + m[2] : t(why || "");
  }
  // the viewer isn't heard: for the rest of the call, or until the microphone
  // opens
  function callDeaf(why) {
    callSess.deaf = why;
    tellCallWhy(why, t("Can't hear you: {why}", { why: callSaid(why) }));
    drawCallBar();
  }
  // what the model sends of an answer
  var CALL_ANSWERS = ["audio", "replyDelta", "reply", "tool"];
  // a typed turn, or a note, over HTTP
  function askCallTurn(a, done) {
    var sess = callSess;
    if (!a.note) setCallState("thinking");
    callAPI({ op: "turn", callId: sess.id, text: a.text, note: a.note, frameBase64: a.frame && a.frame.data || "", frameMime: a.frame && a.frame.mime || "" }).then(function (j) {
      var err = j && j.error;
      if (callSess === sess) { // an answer of a call hung up on is dropped
        if (err) setCallState("listening");
        else if (!a.note) deliverCallReply(j);
      }
      done(err);
    }, function (e) {
      if (callSess === sess) setCallState("listening");
      done({ code: "upstream_error", message: e.message });
    });
  }
  // the voice model's connection ended before it answered what was typed:
  // each is asked over HTTP once, in the order it was typed, until one fails
  function askCallAgain() {
    var sess = callSess, a = sess.asked.shift();
    if (!a) return;
    askCallTurn(a, function (err) {
      if (callSess !== sess) return;
      if (!err) return askCallAgain();
      sess.asked = [];
      callTrouble(err);
    });
  }
  function drawCallBar() {
    if (!callSess) {
      drawCallWhy("");
      if (callBar) { callBar.remove(); callBar = null; }
      return;
    }
    if (!callBar) {
      var lbl = el("span", "what");
      var muteBtn = button(t("Mute"));
      muteBtn.addEventListener("click", function () {
        if (!callSess) return;
        if (!callMuted(callSess)) callSess.viewerMuted = true;
        else {
          callSess.muted = callSess.viewerMuted = false;
          if (callSess.realtime && !callSess.mic) callMic(callSess, true);
        }
        drawCallBar();
      });
      var endBtn = button(t("Hang up"), "primary");
      endBtn.addEventListener("click", function () { endCallSess("viewer_ended"); });
      callBar = el("div", "call-bar", [el("span", "cdot"), lbl, muteBtn, endBtn]);
      callBar.setAttribute("role", "status");
      ui.appendChild(callBar);
    }
    var st = callSess.state;
    callBar.classList.toggle("muted", callMuted(callSess));
    callBar.querySelector(".what").textContent = st === "speaking" ? t("Speaking") : st === "thinking" ? t("Thinking") : callSess.deaf ? t("Can't hear you") : callSess.noVoice ? t("No voice") : t("Voice call");
    callBar.querySelector(".what").title = callSess.deaf ? callSaid(callSess.deaf) : callSess.noVoice || "";
    callBar.querySelectorAll("button")[0].textContent = callMuted(callSess) ? t("Unmute") : t("Mute");
  }
  function setCallState(st, reason) {
    if (callSess) callSess.state = st;
    emitCallEv(reason ? { type: "state", state: st, reason: reason } : { type: "state", state: st });
    drawCallBar();
  }
  function deliverCallReply(j) {
    if (!callSess) return;
    if (j && j.closing && !callSess.closingNotified) {
      callSess.closingNotified = true;
      emitCallEv({ type: "closing", reason: j.closing.reason || "time_limit", remainingMs: j.closing.remainingMs | 0 });
    }
    if (j.userText) emitCallEv({ type: "user", text: j.userText });
    if (Array.isArray(j.toolCalls) && j.toolCalls.length) {
      j.toolCalls.forEach(function (tc) { emitCallEv({ type: "tool", id: tc.id, name: tc.name, input: tc.input }); });
    }
    if (j.replyText) {
      emitCallEv({ type: "replyText", text: j.replyText });
      emitCallEv({ type: "reply", text: j.replyText });
      if (j.audioBase64 && typeof Audio === "function") {
        stopCallAudio();
        setCallState("speaking");
        var au = new Audio("data:" + (j.audioMime || "audio/mpeg") + ";base64," + j.audioBase64);
        au.playbackRate = callSess.speed || 1;
        callAudio = au;
        // once, and not for a reply that was stopped
        var over = function (e) {
          if (callAudio !== au) return;
          callAudio = null;
          if (!callSess) return;
          if (e) callTrouble({ code: "playback_failed", message: "the browser didn't play the reply" + (e.message ? ": " + e.message : "") }, true, t("the browser didn't play the reply"));
          setCallState("listening");
        };
        au.onended = function () { over(); };
        au.onerror = function () { over(au.error || {}); };
        au.play().then(function () {
          if (callAudio !== au || !callSess) return;
          callSess.noVoice = "";
          if (callSess.told && callSess.told === callSess.deaf) return;
          callSess.told = "";
          drawCallWhy("");
        }, over);
        return;
      }
      if (j.speechError) callTrouble(j.speechError, true, callSaid(j.speechError.message));
    }
    if (j.replyError) callTrouble(j.replyError);
    if (callSess && !(Array.isArray(j.toolCalls) && j.toolCalls.length)) setCallState("listening");
  }
  function endCallSess(reason) {
    stopCallAudio();
    stopCallRealtime();
    var prev = callSess;
    if (prev && prev.closingTimer) { clearTimeout(prev.closingTimer); prev.closingTimer = 0; }
    callSess = null;
    if (callAsk) callAsk.done("dismissed");
    drawCallBar();
    emitCallEv({ type: "state", state: "idle", reason: reason || "ended" });
    if (prev && prev.id) return callAPI({ op: "end", callId: prev.id }).catch(function () {});
    return Promise.resolve();
  }
  function handleCallRPC(d) {
    var done = function (res, err) {
      toPage(err ? { type: "call-done", req: d.req, error: err } : { type: "call-done", req: d.req, result: res });
    };
    var args = Array.isArray(d.args) ? d.args : [];
    switch (d.method) {
      case "start":
        if (callSess) endCallSess("replaced");
        var opts = args[0] || {};
        callSess = { id: "", state: "starting", muted: false, viewerMuted: false, mic: false, opening: false, speed: Number(opts.speed) || 1, shared: null, pendingFrame: null, lastFrame: null, asked: [], answering: false, realtime: false };
        setCallState("starting");
        var start = { op: "start" };
        CALL_OPTS.forEach(function (k) { if (opts[k] !== undefined) start[k] = opts[k]; });
        callAPI(start).then(function (j) {
          if (j && j.error) { endCallSess(j.error.code); return done(null, j.error); }
          if (!callSess) return done(null, { code: "ended", message: "call ended" });
          callSess.id = j.callId;
          callSess.canShare = !!j.canShare;
          callSess.micRate = j.micRate;
          if (j.maxDurationMs > 0) {
            var lead = j.closingLeadMs > 0 ? j.closingLeadMs : 60000;
            var delay = Math.max(0, j.maxDurationMs - lead);
            var sessRef = callSess;
            sessRef.closingTimer = setTimeout(function () {
              if (callSess !== sessRef || sessRef.closingNotified) return;
              sessRef.closingNotified = true;
              emitCallEv({ type: "closing", reason: "time_limit", remainingMs: lead });
            }, delay);
          }
          setCallState("listening");
          if (j.mode === "realtime" && j.wsPath) openCallRealtimeWS(j.wsPath, j.callId);
          deliverCallReply(j);
          done({ callId: j.callId, mode: j.mode || "pipeline" });
        }, function (e) { endCallSess("unavailable"); done(null, { code: "unavailable", message: e.message }); });
        break;
      case "end":
        endCallSess("ended").then(function () { done(undefined); }, function () { done(undefined); });
        break;
      case "interrupt":
        stopCallAudio();
        callWSSend({ type: "interrupt" });
        if (callSess) {
          callSess.asked = callSess.asked.filter(function (a) { return a.note; });
          setCallState("listening");
        }
        done(undefined);
        break;
      case "mute":
        if (callSess) { callSess.muted = args.length ? !!args[0] : !callSess.muted; drawCallBar(); }
        done(!!(callSess && callMuted(callSess)));
        break;
      case "holdTurn":
        if (callSess) {
          callSess.held = args.length ? !!args[0] : true;
          callWSSend({ type: "holdTurn", held: callSess.held });
        }
        done(!!(callSess && callSess.held));
        break;
      case "endTurn":
        if (callSess) callSess.held = false;
        callWSSend({ type: "commit" });
        done(undefined);
        break;
      case "canShare":
        done(!!(callSess && callSess.canShare));
        break;
      case "share":
        if (callSess) {
          callSess.shared = args[0] || null;
          if (!callSess.shared) callSess.lastFrame = null;
        }
        done(true);
        break;
      case "frame":
        if (callSess) {
          var fr = args[0] || null;
          callSess.lastFrame = fr;
          if (fr && fr.data && callWSSend({ type: "frame", mime: fr.mime || "image/jpeg", data: fr.data })) callSess.pendingFrame = null;
          else callSess.pendingFrame = fr;
        }
        done(undefined);
        break;
      case "type":
      case "note":
        if (!callSess || !callSess.id) return done(null, { code: "ended", message: "no active call" });
        var pf = callSess.pendingFrame;
        var said = { text: String(args[0] || ""), note: d.method === "note", frame: pf };
        callSess.pendingFrame = null;
        if (callSess.realtime && callWS && callWS.readyState === 1) {
          if (pf && pf.data) callWSSend({ type: "frame", mime: pf.mime || "image/jpeg", data: pf.data });
          if (d.method === "type") setCallState("thinking");
          callWSSend({ type: "text", text: said.text, note: said.note });
          if (!said.note) said.frame = pf || callSess.lastFrame;
          callSess.asked.push(said);
          done(undefined);
          break;
        }
        askCallTurn(said, function (err) { done(err ? null : undefined, err); });
        break;
      case "toolResult":
        if (!callSess || !callSess.id) return done(undefined);
        setCallState("thinking");
        if (callSess.realtime && callWS && callWS.readyState === 1) {
          var tr = args[0] || {};
          callWSSend({ type: "toolResult", id: tr.id || "", name: tr.name || "", content: String(tr.content || ""), isError: !!tr.isError });
          done(undefined);
          break;
        }
        callAPI({ op: "toolResult", callId: callSess.id, results: [args[0]] }).then(function (j) {
          if (j && !j.error) deliverCallReply(j);
          else if (callSess) { callTrouble(j && j.error); setCallState("listening"); }
          done(undefined);
        }, function (e) { if (callSess) { callTrouble({ code: "upstream_error", message: e.message }); setCallState("listening"); } done(undefined); });
        break;
      case "setLanguage":
      case "setVoice":
      case "setSpeed":
        if (!callSess || !callSess.id) return done(undefined);
        var patch = { op: "config", callId: callSess.id };
        if (d.method === "setLanguage") patch.language = String(args[0] || "");
        if (d.method === "setVoice") patch.voice = String(args[0] || "");
        if (d.method === "setSpeed") { patch.speed = Number(args[0]) || 1; callSess.speed = patch.speed; }
        if (callSess.realtime && callWS && callWS.readyState === 1) callWSSend(Object.assign({ type: "config" }, patch));
        callAPI(patch).then(function () { done(undefined); }, function () { done(undefined); });
        break;
      default:
        done(undefined);
    }
  }

  // -- desktop (native Magpie desktop host & 3-tier permissions) --------
  var desktopES = null, desktopAsk = null;
  function ensureDesktopEvents() {
    if (desktopES) return;
    // what a program said while no stream was open is said to nobody: it
    // stays open for as long as the page does
    desktopES = stream("/desktop/events", function (ev) { toPage({ type: "desktop-ev", ev: ev }); });
  }
  function desktopAPI(module, method, args) {
    return desktopPost({ module: module, method: method, args: args || [] });
  }
  // the viewer's own choice of tier: a field of its own, which nothing the
  // page asks for through desktopAPI can carry. More access is given in
  // answer to a question the gateway knows is up (holdPlain's id)
  function setDesktopTier(tier, id) { return desktopPost({ tier: tier, id: id }); }
  function desktopPost(body, last) {
    return fetch(C.api + "/desktop", {
      method: "POST",
      keepalive: !!last,
      body: JSON.stringify(Object.assign({}, body, { t: C.token, version: C.pinned ? C.version : shown })),
      headers: { "Content-Type": "text/plain" },
      cache: "no-store"
    }).then(function (r) {
      return r.json().catch(function () { return { ok: false, error: { code: "EIO", message: "status " + r.status } }; });
    });
  }
  function askDesktopTier(tier) {
    var tierLabel = tier === "full" ? t("Full tier") : tier === "app" ? t("App tier") : t("Default tier");
    return askDesktop("tier", {
      q: t("Grant “{name}” {tier} desktop access?", { name: C.title || "", tier: tierLabel }),
      more: tier === "full" && el("div", "dwarn", [t("Full computer access lets this artifact read/write any file and run commands on this computer.")]),
      no: t("Don't allow"), yes: t("Allow"), declined: "viewer declined desktop tier upgrade",
      then: function (id) { return setDesktopTier(tier, id); }
    });
  }
  // a window of its own on the viewer's desktop, away from this bar that
  // says whose page it is: the viewer says yes to the first one
  function askDesktopInstall(args) {
    return desktopAPI("install", "state").then(function (j) {
      var go = function () { return desktopAPI("install", "request", args); };
      if (j && j.ok && j.value === "installed") return go();
      return askDesktop("install", {
        q: t("Install “{name}”?", { name: C.title || "" }),
        more: el("div", "size", [t("It opens in its own window, always at its newest version.")]),
        no: t("Cancel"), yes: t("Install"), declined: "viewer declined to install", then: go
      });
    });
  }
  // one question at a time; asked again while it is up, the same answer
  function askDesktop(kind, o) {
    if (desktopAsk && desktopAsk.kind === kind) return desktopAsk.p;
    if (asking()) return Promise.resolve({ ok: false, error: { code: "EBUSY", message: "the viewer is being asked something else" } });
    var node = el("div", "pop save");
    node.setAttribute("role", "alertdialog");
    node.appendChild(el("div", "ask", [o.q]));
    if (o.more) node.appendChild(o.more);
    var no = button(o.no), yes = button(o.yes, "primary");
    node.appendChild(el("div", "acts", [no, yes]));
    var arm = armAsk([no, yes]);
    var mine = { node: node, kind: kind };
    mine.p = new Promise(function (res) {
      mine.done = function (ok) {
        if (desktopAsk !== mine) return;
        desktopAsk = null;
        node.classList.remove("in");
        setTimeout(function () { node.remove(); }, 120);
        if (!ok) {
          arm.end();
          return res({ ok: false, error: { code: "EPERM", message: o.declined } });
        }
        // the answer names its question, which is over once it is given
        o.then(arm.id()).catch(function (e) { return { ok: false, error: { code: "EIO", message: e.message } }; }).then(function (j) { arm.end(); res(j); });
      };
    });
    desktopAsk = mine;
    no.addEventListener("click", function () { mine.done(false); });
    yes.addEventListener("click", function () { mine.done(true); });
    ui.appendChild(node);
    node.getBoundingClientRect();
    node.classList.add("in");
    return mine.p;
  }
  // The clipboard holds what the viewer copied anywhere, a password too, and
  // what they paste next. So below Full, whose commands reach it anyway, a
  // page writes it when they click, and reads it as paste.read() does: once
  // they said yes to that, when they click. The question for a tier doesn't
  // name the clipboard.
  function desktopClipboard(method, args) {
    var clicked = function () { var ua = navigator.userActivation; return !!ua && ua.isActive; };
    var refused = function (why) { return { ok: false, error: { code: "EPERM", message: why } }; };
    var go = function () { return desktopAPI("clipboard", method, args); };
    var writes = method === "writeText" || method === "clear";
    if (writes && clicked()) return go();
    return desktopAPI("permissions", "state").then(function (j) {
      var tier = j && j.ok && j.value && j.value.tier;
      if (tier === "full") return go();
      if (writes) return refused("the clipboard is written when the viewer clicks: call it from the click");
      if (tier !== "app") return refused("reading the clipboard needs the App tier");
      return pasteAllowed().then(function (a) {
        if (a !== "granted") return refused(a === "denied" ? "the viewer did not allow clipboard access" : "the viewer did not answer");
        return clicked() ? go() : refused("the clipboard is read when the viewer clicks: call it from the click");
      });
    });
  }
  function handleDesktopRPC(d) {
    ensureDesktopEvents();
    var done = function (j) {
      if (j && j.ok) toPage({ type: "desktop-done", req: d.req, value: j.value });
      else toPage({ type: "desktop-done", req: d.req, error: (j && j.error) || { code: "EIO", message: "desktop call failed" } });
    };
    var no = function (code, message) { done({ ok: false, error: { code: code, message: message } }); };
    if (typeof d.module !== "string" || typeof d.method !== "string") return no("EINVAL", "module and method are strings");
    var args = Array.isArray(d.args) ? d.args : [];
    // the page may read its tier and ask for one; only the viewer sets it
    if (d.module === "permissions" && d.method !== "state") {
      if (d.method !== "request") return no("EPERM", "only the viewer sets the desktop tier");
      // one of two exact words, so the question names the tier it gives
      var want = args[0] || "app";
      if (want !== "app" && want !== "full") return no("EINVAL", "tier must be app or full");
      askDesktopTier(want).then(done);
      return;
    }
    (d.module === "install" && d.method === "request" ? askDesktopInstall(args)
      : d.module === "clipboard" ? desktopClipboard(d.method, args)
      : desktopAPI(d.module, d.method, args)).then(done, function (e) { done({ ok: false, error: { code: "EIO", message: e.message } }); });
  }

  // the page's Permissions: what the viewer decided for this artifact,
  // and where they change it. serves: what the page can be allowed
  var perms = null;
  function openPerms(req, serves) {
    var answer = function () { toPage({ type: "perms-closed", req: req }); };
    if (perms) return answer();
    perms = { done: function () { perms = null; answer(); } };
    (serves.mcp ? mcpList() : Promise.resolve({})).then(function (j) {
      if (!perms) return;
      drawPerms(serves, (j && j.manifest) || [], answer);
    });
  }
  function drawPerms(serves, manifest, answer) {
    var node = el("div", "pop save perms");
    node.setAttribute("role", "dialog");
    var h = el("div", "ask", [t("Permissions")]);
    h.id = "perms-h";
    node.setAttribute("aria-labelledby", "perms-h");
    node.appendChild(h);
    // the page opens the panel: its choices wait, as a question's do
    var choices = [], arm;
    function row(label, get, set, yesOnly) {
      var seg = el("div", "seg");
      [["prompt", t("Ask")], ["granted", t("Allow")], ["denied", t("Don't allow")]].slice(0, yesOnly ? 2 : 3).forEach(function (o) {
        var b = el("button", get() === o[0] ? "on" : "", [o[1]]);
        b.type = "button";
        b.disabled = true;
        choices.push(b);
        b.setAttribute("aria-pressed", String(get() === o[0]));
        b.addEventListener("click", function () {
          set(o[0]);
          Array.prototype.forEach.call(seg.children, function (x) { x.className = x === b ? "on" : ""; x.setAttribute("aria-pressed", String(x === b)); });
        });
        seg.appendChild(b);
      });
      var name = el("span", "", [label]);
      name.title = label;
      return node.appendChild(el("div", "perm", [name, seg]));
    }
    if (serves.dictation) row(t("Dictation"), grantOf, setGrant);
    if (serves.call || callGrantOf() !== "prompt") row(t("Voice call"), callGrantOf, setCallGrant);
    // desktop's clipboard asks for it too, and an answer is there to take back
    if (serves.paste || pGrantOf() !== "prompt") row(t("Clipboard"), pGrantOf, function (g) {
      setPGrant(g);
      toPage({ type: "grants", grants: grantsOf() });
    });
    // what the page has is always there to take back, named by it or not
    var devs = Array.isArray(serves.devices) ? serves.devices : [];
    devs = DEV_CAPS.filter(function (cap) { return devs.indexOf(cap) >= 0 || activeDelegated.indexOf(cap) >= 0; });
    if (devs.length) {
      devs.forEach(function (cap) {
        row(t(DEV_NAMES[cap] || cap), function () { return devGrantOf(cap); }, function (g) {
          var was = devGrantOf(cap);
          setDevGrant(cap, g);
          syncFrameAllow();
          drawHWPill();
          toPage({ type: "grants", grants: grantsOf(), delegated: activeDelegated.slice() });
          if ((was === "granted") !== (g === "granted")) hotReload(shown, false, shown);
        });
      });
    }
    if (serves.comments) row(t("Comments"), cGrantOf, function (g) {
      setCGrant(g);
      toPage({ type: "grants", grants: grantsOf() });
    });
    if (serves.files) row(t("Files"), fGrantOf, function (g) {
      setFGrant(g);
      toPage({ type: "grants", grants: grantsOf() });
    });
    manifest.forEach(function (m) {
      var part = null, r = mRecOf(m.server);
      row(mWord(m), function () { return mStateOf(m); }, function (g) {
        setMGrant(m, g);
        if (part) part.remove();
        part = null;
        toPage({ type: "grants", grants: grantsOf() });
      });
      // allowed in part: Always allow of a tool, or all that a version
      // before this one said. It is there to take back too.
      if (!r || r.old || r.g === "denied" || mStateOf(m) !== "prompt" || !mSame(r, m)) return;
      var of = r.tools.concat(r.resources ? [t("resources")] : [], r.prompts ? [t("prompts")] : []);
      part = row(t("Always allow {tool}", { tool: of.join(", ") }), function () { return mRecOf(m.server) ? "granted" : "prompt"; }, function (g) {
        setMRec(m.server, g === "granted" ? r : null);
        toPage({ type: "grants", grants: grantsOf() });
      }, true);
    });
    if (Array.isArray(serves.network) && serves.network.length) {
      var nl = el("div", "netlist", [el("div", "nl-h", [t("Network")])]);
      serves.network.forEach(function (o) { nl.appendChild(el("div", "nl-item", [o])); });
      node.appendChild(nl);
    }
    if (serves.desktop) {
      var dSeg = el("div", "seg");
      var dCur = "default";
      var dBtns = [];
      [["default", t("Default tier")], ["app", t("App tier")], ["full", t("Full tier")]].forEach(function (pair) {
        var b = el("button", dCur === pair[0] ? "on" : "", [pair[1]]);
        b.type = "button";
        b.disabled = true;
        choices.push(b);
        dBtns.push({ tier: pair[0], btn: b });
        b.setAttribute("aria-pressed", String(dCur === pair[0]));
        b.addEventListener("click", function () {
          // everything on this computer is said in full before it is given
          (pair[0] === "full" && dCur !== "full" ? askDesktopTier("full") : setDesktopTier(pair[0], arm.id())).then(function (j) {
            if (!j || !j.ok) return;
            dCur = pair[0];
            dBtns.forEach(function (x) { x.btn.className = x.tier === dCur ? "on" : ""; x.btn.setAttribute("aria-pressed", String(x.tier === dCur)); });
          });
        });
        dSeg.appendChild(b);
      });
      var dLbl = el("span", "", [t("Desktop access")]);
      dLbl.title = t("Desktop access");
      node.appendChild(el("div", "perm", [dLbl, dSeg]));
      desktopAPI("permissions", "state").then(function (j) {
        if (!perms || !j || !j.ok || !j.value || !j.value.tier) return;
        dCur = j.value.tier;
        dBtns.forEach(function (x) { x.btn.className = x.tier === dCur ? "on" : ""; x.btn.setAttribute("aria-pressed", String(x.tier === dCur)); });
      }, function () {});
    }
    arm = armAsk(choices);
    var statBox = el("div", "statlist");
    statBox.style.display = "none";
    node.appendChild(statBox);
    function renderStats(st) {
      if (!st) return;
      statBox.style.display = "";
      statBox.textContent = "";
      statBox.appendChild(el("div", "st-h", [t("Storage")]));
      statBox.appendChild(el("div", "statrow", [el("span", "", [t("Versions")]), el("span", "", [sizeOf(st.versionsBytes || 0)])]));
      var dbRight = el("span", "", [t("{n} docs", { n: st.dbDocs || 0 }) + " · " + sizeOf(st.dbBytes || 0)]);
      var dbActs = el("span", "stat-acts");
      var brDB = button(t("Browse data"));
      brDB.addEventListener("click", function () {
        if (perms) perms.done();
        openDBBrowser();
      });
      dbActs.appendChild(brDB);
      if ((st.dbDocs || 0) > 0 || (st.dbBytes || 0) > 0) {
        var clrDB = button(t("Clear data"));
        clrDB.addEventListener("click", function () {
          clrDB.disabled = true;
          shellAPI("clear", { what: "db" }).then(function (j) { renderStats(j && j.stats); }, function () { clrDB.disabled = false; });
        });
        dbActs.appendChild(clrDB);
      }
      var dbRow = el("div", "statrow", [el("span", "", [t("Database")]), dbRight, dbActs]);
      statBox.appendChild(dbRow);
      var asRight = el("span", "", [t("{n} files", { n: st.assetFiles || 0 }) + " · " + sizeOf(st.assetBytes || 0)]);
      var asRow = el("div", "statrow", [el("span", "", [t("Assets")]), asRight]);
      if ((st.assetFiles || 0) > 0 || (st.assetBytes || 0) > 0) {
        var clrAs = button(t("Clear assets"));
        clrAs.addEventListener("click", function () {
          clrAs.disabled = true;
          shellAPI("clear", { what: "assets" }).then(function (j) { renderStats(j && j.stats); }, function () { clrAs.disabled = false; });
        });
        asRow.appendChild(el("span", "stat-acts", [clrAs]));
      }
      statBox.appendChild(asRow);
    }
    shellAPI("stats").then(function (j) { if (perms && j && j.stats) renderStats(j.stats); }, function () {});
    var close = button(t("Close"));
    node.appendChild(el("div", "acts", [close]));
    perms.done = function () {
      if (!perms) return;
      perms = null;
      arm.end();
      node.classList.remove("in");
      setTimeout(function () { node.remove(); }, 120);
      answer();
    };
    close.addEventListener("click", function () { if (perms) perms.done(); });
    ui.appendChild(node);
    node.getBoundingClientRect();
    node.classList.add("in");
    close.focus();
  }

  // a thread's card
  // prefill: the page's sendToClaude into the thread {text, sent(j), onClose}
  // byPage: the page opened it, where it chose, so no click or key meant
  // for the page lands on Resolve, Delete, Try again or a send
  function openCard(id, at, prefill, byPage) {
    var th = byId(id);
    if (!th) return;
    if (pop && pop.thread === id) { closePop(); return; }
    if (pop && pop.dirty && pop.dirty()) return;
    closePop();
    var node = el("div", "pop");
    node.setAttribute("role", "dialog");
    var copyLink = icon("link", t("Copy comment link"));
    copyLink.addEventListener("click", function () {
      var u = location.origin + location.pathname + "#comment=" + encodeURIComponent(id);
      if (navigator.clipboard && navigator.clipboard.writeText) navigator.clipboard.writeText(u).catch(function () {});
      flash(t("Link copied"));
    });
    var resolve = icon(th.resolved ? "reopen" : "check", th.resolved ? t("Reopen") : t("Resolve"));
    var del = icon("trash", t("Delete")), close = icon("close", t("Close"));
    node.appendChild(el("div", "head", [el("div", "where", [whereOf(th)]), copyLink, resolve, del, close]));
    if (th.quote) node.appendChild(el("div", "quote", [th.quote]));
    var msgs = el("div", "msgs");
    node.appendChild(msgs);
    var run = el("div");
    node.appendChild(run);
    // a visitor's thread: answered on the link, in words, by the viewer alone
    var visitors = !!th.link;
    var c = composerBox({
      placeholder: t("Reply"), submitWord: t("Reply"), title: true, images: !visitors,
      alone: visitors, most: visitors ? 2000 : 0,
      // a reply goes on with the agent the thread went to
      agent: th.run && th.run.agent,
      onEsc: function () { closePop(); },
      submit: function (text, toAgent, imgs) {
        var go = function (send) {
          var body = { thread: id, text: text, send: !!send, agent: send || "" };
          if (imgs && imgs.length) body.images = imgs;
          return api("reply", body).then(function (j) {
            // posted: the box empties now, not once the list is back, so
            // the page's next ask finds nothing unsaved
            c.set("");
            if (prefill) { var p = prefill; prefill = null; p.sent(j, send); }
            return load();
          });
        };
        if (!toAgent) return go(false);
        return askPage({ text: text, anchor: th.anchor ? th.anchor.path : null, label: th.label }).then(function (a) {
          return go(!a.handled && toAgent).then(function () { if (a.handled && a.reply) flash(a.reply); });
        });
      }
    });
    node.appendChild(c.node);
    var editingId = null;
    function fill() {
      var cur = byId(id);
      if (!cur) { closePop(); return; }
      msgs.textContent = "";
      cur.comments.forEach(function (cm) {
        var kids = whoNodes(cm).concat(el("time", null, [ago(cm.at)]));
        if (cm.edited) kids.push(el("span", "edited", ["(" + t("Edited") + ")"]));
        var mine = !cm.agent && (cm.author === me || !cm.author);
        // on the link the first one goes with its thread
        var gone = visitors ? cm !== cur.comments[0] : mine && cur.comments.length > 1;
        if (gone || mine && !visitors) {
          var acts = el("span", "wacts");
          if (!visitors) {
            var ed = icon("edit", t("Edit"));
            ed.addEventListener("click", function () { editingId = cm.id; fill(); });
            acts.appendChild(ed);
          }
          if (gone) {
            var x = icon("trash", t("Delete"));
            x.addEventListener("click", function () {
              x.disabled = true;
              api("delete", { thread: id, comment: cm.id }).then(load, function (e) { x.disabled = false; flash(e.message); });
            });
            acts.appendChild(x);
          }
          kids.push(acts);
        }
        var who = el("div", "who", kids);
        var bodyNode;
        if (editingId === cm.id) {
          var eta = el("textarea");
          eta.value = cm.text;
          eta.rows = 2;
          grow(eta);
          var eErr = el("div", "err");
          var eCancel = button(t("Cancel")), eSave = button(t("Save"), "primary");
          eCancel.addEventListener("click", function () { editingId = null; fill(); });
          eSave.addEventListener("click", function () {
            var nv = eta.value.trim();
            if (!nv) return;
            eSave.disabled = true;
            api("edit", { thread: id, comment: cm.id, text: nv }).then(function () { editingId = null; return load(); }, function (e) { eSave.disabled = false; eErr.textContent = e.message; });
          });
          bodyNode = el("div", "editbox", [eta, el("div", "row", [eErr, eCancel, eSave])]);
          requestAnimationFrame(function () { eta.focus(); });
        } else {
          bodyNode = el("div", "text", [cm.text]);
        }
        var mKids = [who, bodyNode];
        if (cm.images && cm.images.length) {
          var ig = el("div", "cimgs view");
          cm.images.forEach(function (imgId) {
            var im = el("img");
            im.src = C.api + "/comment-image/" + encodeURIComponent(imgId) + "?t=" + encodeURIComponent(C.token);
            ig.appendChild(el("div", "cimg", [im]));
          });
          mKids.push(ig);
        }
        msgs.appendChild(el("div", "msg", mKids));
      });
      run.textContent = "";
      var r = cur.run, name = r && agentName(r.agent);
      if (r && (r.state === "working" || r.state === "waiting")) {
        var stop = button(t("Stop"));
        stop.className = "";
        stop.addEventListener("click", function () { api("stop", { thread: id }).then(load, function () {}); });
        run.appendChild(el("div", "run", [el("span", "spin"), el("span", "grow", [t(r.state === "working" ? "{agent} is working…" : "Waiting for {agent}…", { agent: name })]), stop]));
      } else if (r && r.state === "failed") {
        var again = button(t("Try again"));
        again.className = "";
        again.disabled = visitors ? !(visitorAgent && visitorAgent.can) : agent.can !== "available";
        again.addEventListener("click", function () {
          if (visitors) giveVisitors(cur, again);
          else api("send", { thread: id }).then(load, function (e) { flash(e.message); });
        });
        run.appendChild(el("div", "run", [el("span", "grow", [t("{agent} couldn't finish: {error}", { agent: name, error: t(r.error || "") })]), again]));
      }
      if (visitors && !(r && (r.state === "working" || r.state === "waiting"))) visitorRows(cur).forEach(function (n) { run.appendChild(n); });
      resolve.replaceWith(resolve = icon(cur.resolved ? "reopen" : "check", cur.resolved ? t("Reopen") : t("Resolve")));
      resolve.addEventListener("click", function () {
        resolve.disabled = true;
        api("resolve", { thread: id, resolved: !byId(id).resolved }).then(function () { closePop(); return load(); }, function (e) { resolve.disabled = false; flash(e.message); });
      });
      // no box where no answer is taken; words already in it stay
      if (visitors) c.node.hidden = !(cur.onLink && link && link.on) && !c.ta.value.trim();
      msgs.scrollTop = msgs.scrollHeight;
    }
    // delete asks once more, in place, for three seconds
    var armed = 0, delSvg = del.firstChild;
    function disarm() {
      armed = 0;
      del.className = "icon";
      del.textContent = "";
      del.appendChild(delSvg);
    }
    del.addEventListener("click", function () {
      if (!armed) {
        armed = setTimeout(disarm, 3000);
        del.textContent = t("Delete?");
        del.className = "icon danger";
        return;
      }
      clearTimeout(armed);
      api("delete", { thread: id }).then(function () { closePop(); return load(); }, function (e) { disarm(); flash(e.message); });
    });
    close.addEventListener("click", closePop);
    pop = { node: node, thread: id, fill: fill, dirty: function () { return !!c.ta.value.trim(); }, onClose: function () { if (prefill) prefill.onClose(); } };
    fill();
    var p = placed[id], f = frame.getBoundingClientRect(), x, y;
    if (at) { x = at.x; y = at.y; }
    else if (p && typeof p.left === "number") { x = f.left + p.left + 4; y = f.top + p.top + 22; } // under its pin
    else if (p) { x = f.left + p.x; y = f.top + p.y; }
    else { x = innerWidth - (drawer ? 360 : 40); y = innerHeight / 3; }
    if (drawer && x > innerWidth - 360) x = innerWidth - 352 - 14 - 320;
    place(node, Math.max(12, x), y);
    drawPins();
    if (caReg) toPage({ type: "ca-reveal", id: id });
    else if (th.anchor && th.anchor.path) toPage({ type: "reveal", path: th.anchor.path });
    if (caReg && caReg.ui) caSendUI();
    (c.node.hidden ? close : c.ta).focus();
    if (prefill) c.set(prefill.text);
    if (prefill || byPage) {
      pop.plain = holdPlain();
      c.hold(pop.plain.ready);
      holdClicks(node, pop.plain.ready);
    }
  }

  // the page's sendToClaude: the composer, written, for the viewer to send
  function sendFromPage(d, waited) {
    var answer = function (m) { m.type = "sent"; m.req = d.req; toPage(m); };
    if (agent.can !== "available") { answer({ error: "claude_unavailable" }); return; }
    var done = false;
    var o = {
      text: d.text, send: true, anchor: d.anchor || null, label: d.label, at: d.at,
      // posted as a comment alone, it wasn't sent: the page hears so
      done: function (j, sent) { done = true; answer(sent ? { threadId: j.threadId, commentId: j.commentId } : { error: "consent_required" }); },
      onClose: function () { if (!done) answer({ error: "consent_required" }); }
    };
    if (d.threadId) {
      if (!byId(d.threadId)) {
        if (loading && !waited) loading.then(function () { sendFromPage(d, true); });
        else answer({ error: "not_found" });
        return;
      }
      // what is said to a visitor is the viewer's own to write
      if (byId(d.threadId).link || pop && pop.dirty && pop.dirty()) { answer({ error: "unavailable" }); return; }
      if (pop && pop.thread === d.threadId) closePop();
      openCard(d.threadId, null, {
        text: d.text,
        sent: function (j, sent) { answer(sent ? { threadId: d.threadId, commentId: j.commentId } : { error: "consent_required" }); },
        onClose: function () { answer({ error: "consent_required" }); }
      });
      return;
    }
    if (!openComposer(o)) answer({ error: "unavailable" });
  }

  // room.sendToClaudeSession from the page: stage in composer or send on viewer confirmation
  function roomSendFromPage(d) {
    var answer = function (m) { m.type = "room-sent"; m.req = d.req; toPage(m); };
    (loading || Promise.resolve()).then(function () {
      if (agent.can !== "available") return answer({ error: { code: "claude_unavailable", message: t("No agent can take it on this computer") } });
      var payload = d.data;
      if (d.attachPresence && d.presence && typeof d.presence === "object" && Object.keys(d.presence).length) {
        payload = { data: d.data, presence: d.presence };
      }
      var text = JSON.stringify(payload, null, 2);
      if (d.deliver !== "send") {
        if (!openComposer({ text: text, label: C.title || t("The whole page") })) return answer({ error: { code: "unavailable", message: "composer busy" } });
        return answer({ to: "pane" });
      }
      var done = false;
      var o = {
        text: text, send: true, label: C.title || t("The whole page"),
        done: function (j, sent) {
          done = true;
          if (!sent) return answer({ error: { code: "consent_required", message: "the viewer didn't send it" } });
          roomSends[j.threadId] = d.id;
          roomSendStates[j.threadId] = "working";
          answer({ to: "session" });
          toPage({ type: "room-send-status", id: d.id, state: "working" });
        },
        onClose: function () { if (!done) answer({ error: { code: "consent_required", message: "the viewer didn't send it" } }); }
      };
      if (!openComposer(o)) answer({ error: { code: "unavailable", message: "composer busy" } });
    });
  }

  // -- the bar and the list ---------------------------------------------
  var bar = el("div", "bar");
  bar.setAttribute("role", "toolbar");
  var modeBtn = icon("comment", t("Add comments"), " "), listBtn = icon("list", t("Comments"), " ");
  moreBtn = icon("more", t("More"), " ");
  moreBtn.setAttribute("aria-haspopup", "menu");
  moreBtn.setAttribute("aria-expanded", "false");
  var count = el("span", "count");
  listBtn.appendChild(count);
  bar.appendChild(modeBtn);
  bar.appendChild(listBtn);
  bar.appendChild(moreBtn);
  ui.appendChild(bar);
  modeBtn.addEventListener("click", function () { setMode(!mode); });
  listBtn.addEventListener("click", function () { drawer ? closeDrawer() : openDrawer(); });
  moreBtn.addEventListener("click", function () { moreMenu ? closeMoreMenu(true) : openMoreMenu(); });

  // -- more menu, source viewer, find bar, rename, follow bar -----------
  function moreOutside(e) {
    if (moreMenu && !moreMenu.contains(e.target) && (!moreBtn || !moreBtn.contains(e.target))) closeMoreMenu();
  }
  function moreLost() { closeMoreMenu(); }
  function closeMoreMenu(focus) {
    if (!moreMenu) return;
    moreMenu.remove();
    moreMenu = null;
    document.removeEventListener("pointerdown", moreOutside, true);
    removeEventListener("blur", moreLost);
    if (moreBtn) {
      moreBtn.classList.remove("on");
      moreBtn.setAttribute("aria-expanded", "false");
      if (focus) moreBtn.focus();
    }
  }
  function menuItem(icName, label, fn, danger) {
    var s = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    s.setAttribute("viewBox", "0 0 24 24");
    s.setAttribute("aria-hidden", "true");
    s.setAttribute("class", "mic");
    s.innerHTML = SVG[icName] || "";
    var b = el("button", "mi" + (danger ? " danger" : ""), [s, el("span", null, [label])]);
    b.type = "button";
    b.setAttribute("role", "menuitem");
    b.addEventListener("click", function () { closeMoreMenu(); closeInviteMenu(); fn(); });
    return b;
  }
  function openMoreMenu() {
    closeVerMenu();
    closeInviteMenu();
    if (moreMenu) closeMoreMenu();
    var m = el("div", "menu more-menu");
    m.setAttribute("role", "menu");
    m.setAttribute("aria-label", t("More"));

    // Theme switcher
    var tSeg = el("div", "mseg");
    [["system", t("System")], ["light", t("Light")], ["dark", t("Dark")]].forEach(function (pair) {
      var b = el("button", curTheme === pair[0] ? "on" : "", [pair[1]]);
      b.type = "button";
      b.dataset.themeOpt = pair[0];
      b.addEventListener("click", function () {
        applyShellTheme(pair[0]);
        Array.prototype.forEach.call(tSeg.children, function (x) { x.className = x === b ? "on" : ""; });
      });
      tSeg.appendChild(b);
    });
    m.appendChild(el("div", "mgrp", [el("div", "mlbl", [t("Theme")]), tSeg]));

    // Viewport width switcher
    var vSeg = el("div", "mseg");
    [[0, t("Full")], [1280, "1280"], [700, "700"], [400, "400"]].forEach(function (pair) {
      var b = el("button", vpWidth === pair[0] ? "on" : "", [pair[1]]);
      b.type = "button";
      b.dataset.vpOpt = String(pair[0]);
      b.addEventListener("click", function () {
        applyViewport(pair[0]);
        Array.prototype.forEach.call(vSeg.children, function (x) { x.className = x === b ? "on" : ""; });
      });
      vSeg.appendChild(b);
    });
    m.appendChild(el("div", "mgrp", [el("div", "mlbl", [t("Viewport")]), vSeg]));

    m.appendChild(el("div", "msep"));
    m.appendChild(menuItem("code", t("View source"), openSourceDrawer));
    if (versions.length > 1) {
      var prevV = versions.find(function (v) { return v.n < shown; });
      m.appendChild(menuItem("code", t("Compare versions"), function () {
        openDiffDrawer(prevV ? prevV.n : versions[versions.length - 1].n, shown);
      }));
    }
    m.appendChild(menuItem("list", t("Browse data"), openDBBrowser));
    m.appendChild(menuItem("search", t(traceInspectOn ? "Stop inspecting trace" : "Inspect data trace"), function () {
      traceInspectOn = !traceInspectOn;
      toPage({ type: "trace-inspect", on: traceInspectOn });
    }));
    m.appendChild(menuItem("search", t("Find in page"), openFindBar));
    m.appendChild(menuItem("download", t("Export HTML"), function () {
      shellAPI("export", { format: "html" }).then(function (r) { hand(r.blob, r.filename); }, function (e) { flash(e.message); });
    }));
    m.appendChild(menuItem("download", t("Export ZIP"), function () {
      shellAPI("export", { format: "zip" }).then(function (r) { hand(r.blob, r.filename); }, function (e) { flash(e.message); });
    }));
    m.appendChild(menuItem("print", t("Print"), function () { toPage({ type: "print" }); }));

    m.appendChild(el("div", "msep"));
    m.appendChild(menuItem("edit", t("Rename page…"), openRenamePop));
    m.appendChild(menuItem("copy", t("Duplicate"), function () {
      shellAPI("duplicate").then(function (r) {
        flash(t("Duplicated"));
        if (r && r.url) {
          var w = window.open(r.url, "_blank");
          if (!w) location.assign(r.url);
        }
      }, function (e) { flash(e.message); });
    }));
    m.appendChild(menuItem("shield", t("Permissions & storage"), function () {
      // the devices the viewer has answered for, whatever the page says it uses
      openPerms(0, { devices: DEV_CAPS.filter(function (c) { return devGrantOf(c) !== "prompt"; }), dictation: true, paste: true, comments: true, files: true, mcp: true, desktop: pageHasDesktop });
    }));
    m.appendChild(menuItem("trash", t("Delete"), confirmDeleteArtifact, true));

    ui.appendChild(m);
    var r = moreBtn.getBoundingClientRect();
    m.style.right = Math.max(8, innerWidth - r.right) + "px";
    m.style.bottom = Math.max(8, innerHeight - r.top + 6) + "px";
    m.style.transformOrigin = "100% 100%";
    moreMenu = m;
    moreBtn.classList.add("on");
    moreBtn.setAttribute("aria-expanded", "true");
    document.addEventListener("pointerdown", moreOutside, true);
    addEventListener("blur", moreLost);
    requestAnimationFrame(function () { if (moreMenu === m) m.classList.add("in"); });
  }

  // -- a visitor's thread given to an agent -----------------------------
  // What it makes of the page is looked at here first: it is a version once
  // the viewer uses it, and on the link once they update that (drafts.go).
  function giveVisitors(th, b) {
    b.disabled = true;
    // the comments as shown: one that has come since isn't given unseen
    api("send", { thread: th.id, comments: th.comments.map(function (c) { return c.id; }) }).then(load, function (e) { b.disabled = false; flash(e.message); });
  }
  function heldRow() {
    var n = link.held, b = button(t("Update link"));
    b.className = "";
    b.addEventListener("click", function () {
      b.disabled = true;
      shellAPI("link-update", { version: n }).then(function (r) { closeInviteMenu(); setInvite(r); flash(t("Link updated")); return load(); }, function (e) { b.disabled = false; flash(e.message); load(); });
    });
    return el("div", "run", [el("span", "grow", [t("Version {n} isn't on the link yet", { n: n })]), b]);
  }
  var WHYNOT = {
    old: "{agent} can change the page from version {version} on", key: "{agent} can change the page only with Magpie's key",
    model: "Pick a model for {agent} in Magpie to have it change the page", subscription: "Visitors' comments aren't given to a Claude subscription",
    system: "{agent} can't change the page on Windows yet"
  };
  // visitorRows is a visitor's thread's rows under its comments, no run on it
  function visitorRows(th) {
    var rows = [], d = th.draft, r = th.run, failed = r && r.state === "failed";
    if (d) {
      var row = el("div", "run", [el("span", "grow", [t(d.changes ? "{agent} is done" : "{agent} changed nothing", { agent: agentName(r.agent) })])]);
      if (d.changes) {
        var see = button(t("See the change"));
        see.className = "";
        see.addEventListener("click", function () { openChanges(th.id); });
        row.appendChild(see);
      }
      if (d.said) rows.push(el("div", "said", [d.said]));
      rows.push(row);
    } else if (link && link.held && r && r.version) rows.push(heldRow());
    if (th.resolved || !visitorAgent || d && d.changes) return rows;
    var names = { agent: visitorAgent.name, version: visitorAgent.needs || "" };
    if (!visitorAgent.can) {
      if (WHYNOT[visitorAgent.why]) rows.push(el("div", "whynot", [t(WHYNOT[visitorAgent.why], names)]));
    } else if (!failed) {
      var give = button(t("Have {agent} change the page", names));
      give.addEventListener("click", function () { giveVisitors(th, give); });
      rows.push(el("div", "give", [give]));
    }
    return rows;
  }
  // a file's change, a line each: k is its sign, n the lines left out, and
  // before and after the characters left out of a long one
  function diffRows(f) {
    var cut = function (n) { return n ? el("span", "dcut", ["…" + n + "…"]) : null; };
    return f.rows.map(function (r) {
      if (r.k === "…") return el("div", "dskip", [t("Unchanged lines: {n}", { n: r.n })]);
      return el("div", "dl" + (r.k === "+" ? " add" : r.k === "-" ? " del" : ""), [el("span", "dk", [r.k === "=" ? " " : r.k]), el("span", "dt", [cut(r.before), r.t || "", cut(r.after)])]);
    });
  }
  function openChanges(id) {
    closeDrawer();
    closeSourceDrawer();
    if (!(pop && pop.dirty && pop.dirty())) closePop();
    var d = sourceDrawer(t("Changes")), list = el("div", "src-code diff"), sum = "";
    var drop = button(t("Discard")), use = button(t("Use it"), "primary");
    list.tabIndex = 0;
    d.appendChild(list);
    d.appendChild(el("div", "acts", [drop, use]));
    function show() {
      use.disabled = true;
      drop.disabled = false;
      return api("changes", { thread: id }).then(function (j) {
        if (srcDrawer !== d) return;
        var much = j.files.some(function (f) { return f.much; });
        list.textContent = "";
        j.files.forEach(function (f) {
          list.appendChild(el("div", "dfile", [f.name]));
          if (f.much) list.appendChild(el("div", "dskip", [t("Too much changed to show here.")]));
          else diffRows(f).forEach(function (n) { list.appendChild(n); });
        });
        sum = j.sum;
        use.disabled = much;
      }, function (e) {
        if (srcDrawer === d) list.textContent = e.code === "changed" ? t("The page has changed since, and this no longer fits it.") : e.message;
      });
    }
    function act(op) {
      drop.disabled = use.disabled = true;
      api(op, { thread: id, sum: sum }).then(function () {
        if (srcDrawer === d) closeSourceDrawer();
        return load().then(function () { if (!pop) openCard(id); });
      }, function (e) {
        flash(e.code === "changed" ? t("The page has changed. Look again.") : e.message);
        show();
      });
    }
    drop.addEventListener("click", function () { act("discard"); });
    use.addEventListener("click", function () { act("use"); });
    list.focus();
    show();
  }

  function closeSourceDrawer() {
    if (!srcDrawer) return;
    var d = srcDrawer;
    srcDrawer = null;
    d.classList.remove("in");
    setTimeout(function () { d.remove(); }, 200);
  }
  function sourceDrawer(title) {
    var d = el("aside", "drawer source-drawer");
    d.setAttribute("aria-label", title);
    var close = icon("close", t("Close"));
    close.addEventListener("click", closeSourceDrawer);
    d.appendChild(el("div", "top", [el("h2", null, [title]), close]));
    srcDrawer = d;
    ui.appendChild(d);
    requestAnimationFrame(function () { if (srcDrawer === d) d.classList.add("in"); });
    return d;
  }
  function openSourceDrawer() {
    closeDrawer();
    if (srcDrawer) { closeSourceDrawer(); return; }
    var d = sourceDrawer(t("View source"));
    var tabs = el("div", "src-tabs"), metaBar = el("div", "src-bar"), pre = el("pre", "src-code", ["…"]);
    d.appendChild(tabs);
    d.appendChild(metaBar);
    d.appendChild(pre);
    shellAPI("source").then(function (j) {
      if (srcDrawer !== d) return;
      var files = Array.isArray(j && j.files) ? j.files : [];
      var cur = 0;
      function drawFile(idx) {
        cur = idx;
        tabs.textContent = "";
        files.forEach(function (f, i) {
          var tb = el("button", "src-tab" + (i === cur ? " on" : ""), [f.path]);
          tb.type = "button";
          tb.addEventListener("click", function () { drawFile(i); });
          tabs.appendChild(tb);
        });
        var f = files[cur];
        metaBar.textContent = "";
        if (!f) { pre.textContent = ""; return; }
        metaBar.appendChild(el("span", "", [f.path + " · " + sizeOf(f.size || 0)]));
        if (f.binary) {
          pre.textContent = t("Binary file ({size})", { size: sizeOf(f.size || 0) });
        } else if (f.truncated) {
          pre.textContent = t("File too large to preview ({size})", { size: sizeOf(f.size || 0) });
        } else {
          pre.textContent = f.content || "";
          var cp = button(t("Copy"));
          cp.addEventListener("click", function () {
            if (navigator.clipboard && navigator.clipboard.writeText) navigator.clipboard.writeText(f.content || "").catch(function () {});
            cp.textContent = t("Copied");
            setTimeout(function () { cp.textContent = t("Copy"); }, 1200);
          });
          metaBar.appendChild(cp);
        }
      }
      drawFile(0);
    }, function (e) { if (srcDrawer === d) pre.textContent = e.message; });
  }

  function openDiffDrawer(fromVer, toVer) {
    closeDrawer();
    closeSourceDrawer();
    var d = sourceDrawer(t("Compare versions"));
    var fromSel = el("select", "diff-sel"), toSel = el("select", "diff-sel");
    versions.forEach(function (v) {
      var o1 = el("option", null, [t("Version {n}", { n: v.n })]);
      o1.value = String(v.n);
      if (v.n === fromVer) o1.selected = true;
      fromSel.appendChild(o1);
      var o2 = el("option", null, [t("Version {n}", { n: v.n })]);
      o2.value = String(v.n);
      if (v.n === toVer) o2.selected = true;
      toSel.appendChild(o2);
    });
    var barRow = el("div", "src-bar diff-pick", [fromSel, el("span", "", ["→"]), toSel]);
    var list = el("div", "src-code diff", ["…"]);
    d.appendChild(barRow);
    d.appendChild(list);
    function loadDiff() {
      var a = parseInt(fromSel.value, 10) || fromVer;
      var b = parseInt(toSel.value, 10) || toVer;
      list.textContent = "…";
      shellAPI("diff", { version: b, compareVersion: a }).then(function (j) {
        if (srcDrawer !== d) return;
        list.textContent = "";
        var files = Array.isArray(j && j.files) ? j.files : [];
        if (!files.length) {
          list.appendChild(el("div", "dskip", [t("No changes between these versions")]));
          return;
        }
        files.forEach(function (f) {
          var badge = f.status === "added" ? " (+)" : f.status === "removed" ? " (−)" : "";
          list.appendChild(el("div", "dfile", [f.name + badge]));
          if (f.much) list.appendChild(el("div", "dskip", [t("Too much changed to show here.")]));
          else diffRows(f).forEach(function (n) { list.appendChild(n); });
        });
      }, function (e) { if (srcDrawer === d) list.textContent = e.message; });
    }
    fromSel.addEventListener("change", loadDiff);
    toSel.addEventListener("change", loadDiff);
    loadDiff();
  }

  function openDBBrowser() {
    closeDrawer();
    closeSourceDrawer();
    var d = sourceDrawer(t("Browse data"));
    var qInp = el("input", "db-search");
    qInp.type = "search";
    qInp.placeholder = t("Filter by path");
    var newBtn = button(t("New document"));
    var topBar = el("div", "src-bar db-top", [qInp, newBtn]);
    var split = el("div", "db-split");
    var listEl = el("div", "db-list");
    var edWrap = el("div", "db-ed");
    var pathInp = el("input", "db-path");
    pathInp.placeholder = t("Document path (e.g. items/a)");
    var jsonTa = el("textarea", "db-json");
    jsonTa.spellcheck = false;
    var errEl = el("div", "db-err");
    var saveBtn = button(t("Save document"), "primary");
    var delBtn = button(t("Delete"));
    var acts = el("div", "acts", [delBtn, saveBtn]);
    edWrap.appendChild(pathInp);
    edWrap.appendChild(jsonTa);
    edWrap.appendChild(errEl);
    edWrap.appendChild(acts);
    split.appendChild(listEl);
    split.appendChild(edWrap);
    d.appendChild(topBar);
    d.appendChild(split);

    var curDocs = [], curPath = "";
    function selectDoc(doc) {
      errEl.textContent = "";
      if (!doc) {
        curPath = "";
        pathInp.value = "";
        jsonTa.value = "{\n  \n}";
        delBtn.disabled = true;
      } else {
        curPath = doc.path;
        pathInp.value = doc.path;
        jsonTa.value = JSON.stringify(doc.data || {}, null, 2);
        delBtn.disabled = false;
      }
      renderList();
    }
    function renderList() {
      listEl.textContent = "";
      if (!curDocs.length) {
        listEl.appendChild(el("div", "dskip", [t("No documents yet")]));
        return;
      }
      curDocs.forEach(function (doc) {
        var it = el("button", "db-item" + (doc.path === curPath ? " on" : ""), [doc.path]);
        it.type = "button";
        it.addEventListener("click", function () { selectDoc(doc); });
        listEl.appendChild(it);
      });
    }
    function refresh() {
      shellAPI("db_browse", { q: qInp.value }).then(function (j) {
        if (srcDrawer !== d) return;
        curDocs = Array.isArray(j && j.docs) ? j.docs : [];
        renderList();
        if (!curPath && curDocs.length) selectDoc(curDocs[0]);
      }, function (e) { if (srcDrawer === d) errEl.textContent = e.message; });
    }
    newBtn.addEventListener("click", function () { selectDoc(null); pathInp.focus(); });
    qInp.addEventListener("input", refresh);
    saveBtn.addEventListener("click", function () {
      errEl.textContent = "";
      var p = pathInp.value.trim();
      var parsed;
      try { parsed = JSON.parse(jsonTa.value); } catch (e) { errEl.textContent = t("Invalid JSON object"); return; }
      if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) { errEl.textContent = t("Invalid JSON object"); return; }
      saveBtn.disabled = true;
      shellAPI("db_put", { path: p, data: parsed }).then(function () {
        saveBtn.disabled = false;
        curPath = p;
        flash(t("Saved"));
        refresh();
      }, function (e) { saveBtn.disabled = false; errEl.textContent = e.message; });
    });
    delBtn.addEventListener("click", function () {
      var p = pathInp.value.trim();
      if (!p) return;
      delBtn.disabled = true;
      shellAPI("db_delete", { path: p }).then(function () {
        curPath = "";
        flash(t("Deleted"));
        selectDoc(null);
        refresh();
      }, function (e) { delBtn.disabled = false; errEl.textContent = e.message; });
    });
    refresh();
  }

  function closeFindBar() {
    if (!findBar) return;
    findBar.node.remove();
    findBar = null;
    toPage({ type: "find-clear" });
  }
  function updateFindCount(cur, total) {
    if (!findBar) return;
    findBar.cnt.textContent = !findBar.input.value ? "" : (total ? cur + " / " + total : t("No matches"));
  }
  function openFindBar() {
    if (findBar) { findBar.input.focus(); findBar.input.select(); return; }
    var inp = el("input");
    inp.type = "search";
    inp.placeholder = t("Find in page");
    inp.setAttribute("aria-label", t("Find in page"));
    var cnt = el("span", "fcnt");
    var prev = icon("up", t("Previous")), next = icon("chevron", t("Next")), close = icon("close", t("Close"));
    var node = el("div", "findbar", [inp, cnt, prev, next, close]);
    node.setAttribute("role", "search");
    var run = function (dir) { toPage({ type: "find", query: inp.value, dir: dir }); };
    inp.addEventListener("input", function () { run(0); });
    inp.addEventListener("keydown", function (e) {
      if (e.key === "Enter") { e.preventDefault(); run(e.shiftKey ? -1 : 1); }
      else if (e.key === "Escape") { e.preventDefault(); closeFindBar(); }
    });
    prev.addEventListener("click", function () { run(-1); });
    next.addEventListener("click", function () { run(1); });
    close.addEventListener("click", closeFindBar);
    findBar = { node: node, input: inp, cnt: cnt };
    ui.appendChild(node);
    inp.focus();
  }

  function closeRenamePop() {
    if (!renamePop) return;
    var p = renamePop;
    renamePop = null;
    p.node.classList.remove("in");
    setTimeout(function () { p.node.remove(); }, 120);
  }
  function openRenamePop() {
    if (renamePop) { closeRenamePop(); return; }
    var node = el("div", "pop save");
    node.setAttribute("role", "dialog");
    var q = el("div", "ask", [t("Rename")]);
    var inp = el("input", "rename-in");
    inp.type = "text";
    inp.value = C.title || "";
    inp.placeholder = t("Title");
    var no = button(t("Cancel")), yes = button(t("Save"), "primary");
    node.appendChild(q);
    node.appendChild(inp);
    node.appendChild(el("div", "acts", [no, yes]));
    var submit = function () {
      var v = inp.value.trim();
      if (!v) return;
      yes.disabled = true;
      shellAPI("meta", { title: v }).then(function (r) {
        C.title = (r && r.title) || v;
        document.title = C.title;
        frame.title = C.title;
        closeRenamePop();
      }, function (e) { yes.disabled = false; flash(e.message); });
    };
    no.addEventListener("click", closeRenamePop);
    yes.addEventListener("click", submit);
    inp.addEventListener("keydown", function (e) {
      if (e.key === "Enter") { e.preventDefault(); submit(); }
      else if (e.key === "Escape") { e.preventDefault(); closeRenamePop(); }
    });
    renamePop = { node: node, done: closeRenamePop };
    ui.appendChild(node);
    node.getBoundingClientRect();
    node.classList.add("in");
    inp.focus();
    inp.select();
  }

  // confirmPop asks before act, a promise, is done: it stays on a failure
  function confirmPop(ask, sub, word, act) {
    if (renamePop) closeRenamePop();
    var node = el("div", "pop save");
    node.setAttribute("role", "alertdialog");
    node.setAttribute("aria-label", ask);
    var no = button(t("Cancel")), yes = button(word, "primary");
    node.appendChild(el("div", "ask", [ask]));
    node.appendChild(el("div", "size", [sub]));
    node.appendChild(el("div", "acts", [no, yes]));
    var close = function () {
      if (renamePop && renamePop.node === node) renamePop = null;
      node.classList.remove("in");
      setTimeout(function () { node.remove(); }, 120);
    };
    no.addEventListener("click", close);
    yes.addEventListener("click", function () {
      yes.disabled = true;
      act().then(close, function (e) { yes.disabled = false; flash(e.message); });
    });
    renamePop = { node: node, done: close };
    ui.appendChild(node);
    node.getBoundingClientRect();
    node.classList.add("in");
    no.focus();
  }
  function confirmDeleteArtifact() {
    confirmPop(t("Delete?"), C.title || "", t("Delete"), function () {
      return shellAPI("delete").then(function () { flash(t("Deleted")); });
    });
  }

  // who the page says is here. The words are the page's (or another viewer's),
  // so they stay short, and a colour is only a colour: never a url() the
  // viewer would fetch
  function drawFollowBar(peers, following) {
    peers = peers.filter(function (p) { return p && typeof p === "object" && typeof p.peer === "string"; }).slice(0, 12);
    if (!peers.length) {
      if (followBar) { followBar.remove(); followBar = null; }
      return;
    }
    if (!followBar) {
      followBar = el("div", "follow-bar");
      followBar.setAttribute("role", "region");
      followBar.setAttribute("aria-label", t("People"));
      ui.appendChild(followBar);
    }
    followBar.textContent = "";
    peers.forEach(function (p) {
      var on = following === p.peer;
      var dot = el("span", "fdot");
      if (typeof p.color === "string") dot.style.backgroundColor = p.color;
      var name = String(p.name == null ? "" : p.name).replace(/[\s\u0000-\u001f\u007f-\u009f\u200b\u200e\u200f\u2028-\u202e\u2060-\u2069]+/g, " ").trim();
      name = Array.from(name).slice(0, 40).join("") || p.peer.slice(0, 6);
      var b = el("button", "fpeer" + (on ? " on" : ""), [dot, el("span", null, [on ? t("Following {name}", { name: name }) : t("Follow viewer {name}", { name: name })])]);
      b.type = "button";
      b.addEventListener("click", function () {
        if (on) toPage({ type: "room-follow-stop" });
        else toPage({ type: "room-follow", peer: p.peer });
      });
      followBar.appendChild(b);
    });
    if (following) {
      var st = button(t("Stop"));
      st.addEventListener("click", function () { toPage({ type: "room-follow-stop" }); });
      followBar.appendChild(st);
    }
  }

  function openHashComment() {
    var m = (location.hash || "").match(/^#comment=([A-Za-z0-9_-]+)$/);
    if (!m) return;
    var th = byId(m[1]);
    if (!th) return;
    // a link opens the thread on a version it is on
    if (!isHere(th) && base && C.id) {
      if (!unsent()) location.replace(versionURL(th.home) + "#comment=" + th.id);
      return;
    }
    if (th.resolved && tab !== "resolved") { tab = "resolved"; sendPins(); }
    openCard(th.id);
  }
  // the box with words in it that leaving the page would lose
  function unsent() {
    if (pop && pop.dirty && pop.dirty()) return Array.from(pop.node.querySelectorAll("textarea")).pop();
    return drawer && pageComposer && pageComposer.ta.value.trim() ? pageComposer.ta : null;
  }
  addEventListener("hashchange", openHashComment);

  // -- install as an app (app.go) ----------------------------------------
  // The newest page installs from the browser: its button shows where the
  // browser offers it (Chromium), and Library's Install as app opens the
  // page with #install, which asks, or says how in this browser.
  var installEvt = null, installBtn = null, installAsk = null;
  var wantInstall = location.hash === "#install";
  if (wantInstall) history.replaceState(null, "", location.pathname + location.search);
  var standalone = matchMedia("(display-mode: standalone)").matches || navigator.standalone === true;
  if (!C.pinned && C.app) {
    if (navigator.serviceWorker) navigator.serviceWorker.register(C.app + "/app-sw.js", { scope: C.app.replace(/_api$/, "") }).catch(function () {});
    addEventListener("beforeinstallprompt", function (e) {
      e.preventDefault();
      installEvt = e;
      if (!installBtn && !standalone) {
        installBtn = icon("install", t("Install as app"), " ");
        installBtn.addEventListener("click", install);
        bar.insertBefore(installBtn, moreBtn || null);
      }
      if (wantInstall) { wantInstall = false; askInstall(); }
    });
    addEventListener("appinstalled", function () {
      installEvt = null;
      if (installBtn) { installBtn.remove(); installBtn = null; }
      if (installAsk) installAsk.done();
    });
    // no offer by now: the browser can't, or it's installed already
    if (wantInstall && !standalone) setTimeout(function () { if (wantInstall) { wantInstall = false; askInstall(); } }, 2000);
  }
  function install() {
    var e = installEvt;
    if (!e) return;
    // an offer is asked once; the browser makes another if it can
    installEvt = null;
    if (installBtn) { installBtn.remove(); installBtn = null; }
    e.prompt();
  }
  // asked from Library: the browser's own question needs a click in the
  // page, so this one comes first; with no offer, how to do it here
  function askInstall() {
    if (installAsk) return;
    var node = el("div", "pop save");
    node.setAttribute("role", "alertdialog");
    var q = el("div", "ask"), acts = el("div", "acts");
    q.id = "install-q";
    node.setAttribute("aria-labelledby", "install-q");
    node.appendChild(q);
    var done = function () {
      if (installAsk !== mine) return;
      installAsk = null;
      node.classList.remove("in");
      setTimeout(function () { node.remove(); }, 120);
    };
    var mine = { done: done };
    if (installEvt) {
      q.textContent = t("Install “{name}”?", { name: C.title });
      node.appendChild(el("div", "size", [t("It opens in its own window, always at its newest version.")]));
      var no = button(t("Cancel")), yes = button(t("Install"), "primary");
      no.addEventListener("click", done);
      yes.addEventListener("click", function () { done(); install(); });
      acts.appendChild(no);
      acts.appendChild(yes);
    } else {
      var safari = /Safari\//.test(navigator.userAgent) && !/Chrom|Edg\/|Firefox|FxiOS|CriOS/.test(navigator.userAgent);
      q.textContent = safari ? t("In Safari, choose File › Add to Dock.") : window.chrome ? t("Use the app button in the address bar.") : t("This browser can't install apps. Open the page in Chrome, Edge or Safari.");
      var ok = button(t("OK"), "primary");
      ok.addEventListener("click", done);
      acts.appendChild(ok);
    }
    node.appendChild(acts);
    installAsk = mine;
    ui.appendChild(node);
    node.getBoundingClientRect();
    node.classList.add("in");
  }

  // -- comments on the shared link --------------------------------------
  // The link's visitors comment on it once the owner invites them (live.js
  // on the share's site). The button is there only when that site takes
  // comments, which magpie asks it: an older one has no button here.
  // lan is how the page stands on the local network, a link of its own,
  // which no site has a say in.
  var invite = null, lan = null, inviteBtn = null, inviteMenu = null;
  function setInvite(r) { invite = r && r.can ? r : null; drawInvite(); }
  function setLAN(r) { lan = r; drawInvite(); }
  function loadInvite() {
    shellAPI("invite").then(setInvite, function () {});
    shellAPI("lan").then(setLAN, function () {});
  }
  // copyText copies text, or what a promise of it gives, and tells whether
  // it did. It is called in the click itself: a browser may take no later.
  function copyText(text) {
    var cb = navigator.clipboard, w;
    var typed = function (s) {
      var ta = el("textarea");
      ta.value = s;
      ta.style.cssText = "position:fixed;opacity:0";
      ui.appendChild(ta);
      ta.select();
      var ok = false;
      try { ok = document.execCommand("copy"); } catch (e) {}
      ta.remove();
      return ok;
    };
    if (typeof text === "string") {
      if (!cb || !cb.writeText) return Promise.resolve(typed(text));
      w = cb.writeText(text);
    } else {
      var plain = function () { return text.then(function (s) { return cb && cb.writeText ? cb.writeText(s) : typed(s) || Promise.reject(); }); };
      try { w = cb.write([new ClipboardItem({ "text/plain": text.then(function (s) { return new Blob([s], { type: "text/plain" }); }) })]).catch(plain); } catch (e) { w = plain(); }
    }
    return w.then(function () { return true; }, function () { return false; });
  }
  // titled is the shared link as it goes to someone: the page's title, then
  // the address, on one line (GeorgeGogoC on X). A page without a title is
  // "Untitled" (store.go), and its address goes alone.
  function titled(url) {
    var name = String(C.title || "").replace(/\s+/g, " ").trim();
    return name && name !== "Untitled" ? name + " " + url : url;
  }
  function inviteCopy(yes) {
    yes.disabled = true;
    var on = shellAPI("invite-on").then(function (r) { setInvite(r); return titled(r.url); }), copied = copyText(on);
    on.then(function () {
      fetchList("pull");
      return copied;
    }).then(function (ok) {
      if (!ok) return openInviteMenu(); // which has Copy link now
      closeInviteMenu();
      flash(t("Link copied"));
    }, function (e) { yes.disabled = false; flash(e.message); });
  }
  function drawInvite() {
    if (!invite && !lan) {
      closeInviteMenu();
      if (inviteBtn) { inviteBtn.remove(); inviteBtn = null; }
      return;
    }
    if (!inviteBtn) {
      inviteBtn = icon("invite", "", "inv");
      inviteBtn.setAttribute("aria-haspopup", "dialog");
      inviteBtn.setAttribute("aria-expanded", "false");
      inviteBtn.addEventListener("click", function () { inviteMenu ? closeInviteMenu(true) : openInviteMenu(); });
      bar.insertBefore(inviteBtn, installBtn || moreBtn);
    }
    var name = invite ? t("Invite comments") : t("Share");
    inviteBtn.title = name;
    inviteBtn.setAttribute("aria-label", name);
    inviteBtn.classList.toggle("live", !!(invite && invite.on || lan && lan.on));
  }
  function inviteOutside(e) {
    if (inviteMenu && !inviteMenu.contains(e.target) && !inviteBtn.contains(e.target)) closeInviteMenu();
  }
  function inviteLost() { closeInviteMenu(); }
  function closeInviteMenu(focus) {
    if (!inviteMenu) return;
    inviteMenu.remove();
    inviteMenu = null;
    document.removeEventListener("pointerdown", inviteOutside, true);
    removeEventListener("blur", inviteLost);
    if (inviteBtn) {
      inviteBtn.classList.remove("on");
      inviteBtn.setAttribute("aria-expanded", "false");
      if (focus) inviteBtn.focus();
    }
  }
  // lanLine is the one thing to know about the local network's link, if any
  function lanLine() {
    if (lan.cant) return lan.cant === "container" ? t("magpie runs in a container, which others on your network can't reach.") : t("This computer isn't on a local network, so it can't share there.");
    if (!lan.on) return "";
    if (lan.away) return t("This computer is on another network now. The link opens again once it's back.");
    if (lan.down) return t("The link can't be opened right now. Check that magpie's gateway is running.");
    if (lan.was) return t("Another program took the port, so links sent before don't open. Send this one.");
    return lan.asks ? t("If it doesn't open for others, allow magpie in this computer's firewall.") : "";
  }
  function lanShare() {
    var on = shellAPI("lan-on").then(function (r) { setLAN(r); return r.urls ? titled(r.urls[0]) : Promise.reject(new Error(lanLine())); }), copied = copyText(on);
    on.then(function () { return copied; }).then(function (ok) {
      load();
      if (ok) flash(t("Link copied"));
      openInviteMenu(); // which has the link, and what it may need
    }, function (e) { flash(e.message); });
  }
  function lanRows(m) {
    if (!lan) return;
    if (m.firstChild) m.appendChild(el("div", "msep"));
    var say = lanLine(), note = say && el("div", "whynot", [say]);
    if (lan.on) {
      m.appendChild(el("div", "mlbl", [t("Local network")]));
      if (lan.away) m.appendChild(note); // why there is no link, before what to do
      (lan.urls || []).forEach(function (u) {
        var many = lan.urls.length > 1;
        m.appendChild(menuItem("link", t("Copy link") + (many ? " · " + new URL(u).hostname : ""), function () {
          copyText(titled(u)).then(function (ok) { flash(ok ? t("Link copied") : u); });
        }));
      });
      if (lan.away && !lan.cant) m.appendChild(menuItem("lan", t("Share on this network"), lanShare));
      m.appendChild(menuItem("linkOff", t("Stop sharing"), function () {
        confirmPop(t("Stop sharing on the local network?"), t("The link stops working. The page and visitors' comments stay on this computer."), t("Stop sharing"), function () {
          return shellAPI("lan-off").then(function (r) { setLAN(r); load(); });
        });
      }, true));
    } else {
      var b = menuItem("lan", t("Share on local network"), lanShare);
      b.disabled = !!lan.cant;
      m.appendChild(b);
    }
    if (note && !note.parentNode) m.appendChild(note);
  }
  function openInviteMenu() {
    if (!invite && !lan) return;
    closeVerMenu();
    closeMoreMenu();
    closeInviteMenu();
    var m = el("div", "menu inv-menu");
    m.setAttribute("role", "dialog");
    m.setAttribute("aria-label", invite ? t("Invite comments") : t("Share"));
    var held = link && link.held;
    if (held) m.appendChild(heldRow());
    if (invite && !invite.on && !held) {
      var yes = button(t("Invite and copy link"), "primary");
      yes.addEventListener("click", function () { inviteCopy(yes); });
      m.appendChild(el("div", "inv-ask", [t("Anyone with the link can open this page on {host}, comment, and see each other's comments. Your own stay on this computer, except answers to visitors.", { host: invite.host }), yes]));
    }
    if (invite && invite.url) {
      if (!invite.on || held) m.appendChild(el("div", "msep"));
      if (lan && lan.on) m.appendChild(el("div", "mlbl", [t("Internet")]));
      m.appendChild(menuItem("link", t("Copy link"), function () {
        var u = invite.url;
        copyText(titled(u)).then(function (ok) { flash(ok ? t("Link copied") : u); });
      }));
      if (invite.on) m.appendChild(menuItem("commentOff", t("Stop comments"), function () {
        shellAPI("invite-off").then(function (r) { setInvite(r); load(); }, function (e) { flash(e.message); });
      }));
      m.appendChild(menuItem("linkOff", t("Stop sharing"), function () {
        // they are copied here first, or it stays up
        var kept = invite.on || threads.some(function (th) { return th.link; });
        confirmPop(lan && lan.on ? t("Stop sharing on the internet?") : t("Stop sharing?"), kept ? t("The link stops working. The page and visitors' comments stay on this computer.") : t("The link stops working. The page stays on this computer."), t("Stop sharing"), function () {
          return shellAPI("unshare").then(function (r) { setInvite(r); load(); });
        });
      }, true));
    }
    lanRows(m);
    ui.appendChild(m);
    var r = inviteBtn.getBoundingClientRect();
    m.style.right = Math.max(8, innerWidth - r.right) + "px";
    m.style.bottom = Math.max(8, innerHeight - r.top + 6) + "px";
    m.style.transformOrigin = "100% 100%";
    inviteMenu = m;
    inviteBtn.classList.add("on");
    inviteBtn.setAttribute("aria-expanded", "true");
    document.addEventListener("pointerdown", inviteOutside, true);
    addEventListener("blur", inviteLost);
    requestAnimationFrame(function () { if (inviteMenu === m) m.classList.add("in"); });
  }

  // -- version switcher -------------------------------------------------
  function verOutside(e) {
    if (verMenu && !verMenu.contains(e.target) && (!verBtn || !verBtn.contains(e.target))) closeVerMenu();
  }
  function verLost() { closeVerMenu(); }
  function closeVerMenu(focus) {
    if (!verMenu) return;
    verMenu.remove();
    verMenu = null;
    document.removeEventListener("pointerdown", verOutside, true);
    removeEventListener("blur", verLost);
    if (verBtn) {
      verBtn.classList.remove("on");
      verBtn.setAttribute("aria-expanded", "false");
      if (focus) verBtn.focus();
    }
  }
  function verBy(v) {
    return v.agent === "page" ? t("Saved from the page") : (v.agentName || v.agent || "");
  }
  function versionURL(n) { return base + C.id + (n === latest ? "" : "@" + n) + "/"; }
  function switchVersion(n) {
    closeVerMenu();
    if (!base || !C.id) return;
    if (n === shown && (n !== latest || !C.pinned)) return;
    location.assign(versionURL(n));
  }
  function openVerMenu(keepFocus) {
    if (!verBtn || !versions.length) return;
    if (verMenu) closeVerMenu();
    var m = el("div", "menu ver-menu");
    m.setAttribute("role", "menu");
    m.setAttribute("aria-label", t("Versions"));
    var items = versions.map(function (v) {
      var tick = document.createElementNS("http://www.w3.org/2000/svg", "svg");
      tick.setAttribute("viewBox", "0 0 24 24");
      tick.setAttribute("aria-hidden", "true");
      tick.setAttribute("class", "tick");
      var cur = v.n === shown;
      if (cur) tick.innerHTML = SVG.check;
      var label = t("Version {n}", { n: v.n }) + (v.label ? " · " + v.label : "");
      var title = el("span", "mi-title", [el("span", "mi-name", [label]), v.n === latest ? el("span", "mi-tag", [t("Latest")]) : null]);
      var meta = [verBy(v), v.at ? ago(v.at) : ""].filter(Boolean).join(" · ");
      var body = el("span", "mi-body", [title, meta ? el("span", "mi-note", [meta]) : null]);
      var kids = [tick, body];
      if (!cur) {
        var diffChip = el("span", "ver-diff-btn", [t("Diff")]);
        diffChip.setAttribute("role", "button");
        diffChip.tabIndex = 0;
        diffChip.addEventListener("click", function (ev) {
          ev.stopPropagation();
          closeVerMenu();
          openDiffDrawer(v.n, shown);
        });
        kids.push(diffChip);
      }
      var it = el("button", "mi", kids);
      it.type = "button";
      it.tabIndex = -1;
      it.setAttribute("role", "menuitemradio");
      it.setAttribute("aria-checked", String(cur));
      it.dataset.version = String(v.n);
      it.addEventListener("click", function () { switchVersion(v.n); });
      m.appendChild(it);
      return it;
    });
    m.addEventListener("keydown", function (e) {
      var i = items.indexOf(document.activeElement), n = items.length;
      if (e.key === "ArrowDown" || e.key === "ArrowUp" || e.key === "Home" || e.key === "End") {
        e.preventDefault();
        i = e.key === "Home" ? 0 : e.key === "End" ? n - 1 : (i + (e.key === "ArrowDown" ? 1 : n - 1)) % n;
        items[i].focus();
      } else if (e.key === "Escape") {
        e.preventDefault();
        closeVerMenu(true);
      } else if (e.key === "Tab") {
        closeVerMenu();
      }
    });
    ui.appendChild(m);
    var r = verBtn.getBoundingClientRect();
    m.style.right = Math.max(8, innerWidth - r.right) + "px";
    m.style.bottom = Math.max(8, innerHeight - r.top + 6) + "px";
    m.style.transformOrigin = "100% 100%";
    verMenu = m;
    verBtn.classList.add("on");
    verBtn.setAttribute("aria-expanded", "true");
    document.addEventListener("pointerdown", verOutside, true);
    addEventListener("blur", verLost);
    requestAnimationFrame(function () { if (verMenu === m) m.classList.add("in"); });
    if (keepFocus !== null) {
      var target = keepFocus ? m.querySelector('[data-version="' + keepFocus + '"]') : null;
      if (!target) {
        for (var j = 0; j < versions.length; j++) if (versions[j].n === shown) { target = items[j]; break; }
      }
      (target || items[0]).focus();
    }
  }
  function syncVerBtn() {
    var show = versions.length > 1 || (C.pinned && versions.length > 0);
    if (!show) {
      closeVerMenu();
      if (verBtn) { verBtn.remove(); verBtn = null; }
      verKey = "";
      return;
    }
    if (!verBtn) {
      verBtn = el("button", "ver");
      verBtn.type = "button";
      verBtn.title = t("Versions");
      verBtn.setAttribute("aria-label", t("Versions"));
      verBtn.setAttribute("aria-haspopup", "menu");
      verBtn.setAttribute("aria-expanded", "false");
      verBtn.addEventListener("click", function () { verMenu ? closeVerMenu(true) : openVerMenu(); });
      bar.insertBefore(verBtn, installBtn || moreBtn || null);
    }
    var nextKey = versions.map(function (v) { return v.n + ":" + (v.label || ""); }).join(",") + "|" + shown + "|" + latest;
    if (nextKey !== verKey) {
      verKey = nextKey;
      verBtn.textContent = "";
      verBtn.appendChild(el("span", null, ["v" + shown]));
      var chev = document.createElementNS("http://www.w3.org/2000/svg", "svg");
      chev.setAttribute("viewBox", "0 0 24 24");
      chev.setAttribute("aria-hidden", "true");
      chev.innerHTML = SVG.chevron;
      verBtn.appendChild(chev);
      if (verMenu) {
        var focused = document.activeElement && verMenu.contains(document.activeElement) ? document.activeElement.dataset.version : null;
        openVerMenu(focused);
      }
    }
  }

  function openDrawer() {
    if (drawer) return;
    closeVerMenu();
    drawer = el("aside", "drawer");
    drawer.setAttribute("aria-label", t("Comments"));
    ui.appendChild(drawer);
    requestAnimationFrame(function () { if (drawer) drawer.classList.add("in"); });
    render();
  }
  function closeDrawer() {
    if (!drawer) return;
    var d = drawer;
    drawer = null;
    stopMic(d);
    d.classList.remove("in");
    setTimeout(function () { d.remove(); }, 200);
    if (tab === "resolved") { tab = "open"; sendPins(); }
    render();
  }
  var pageComposer = null, othersOpen = false;
  function fillDrawer() {
    var keep = pageComposer && pageComposer.ta.value;
    var filterFocus = drawer && document.activeElement && document.activeElement.className === "dfilt-in";
    stopMic(drawer);
    drawer.textContent = "";
    var close = icon("close", t("Close"));
    close.addEventListener("click", closeDrawer);
    drawer.appendChild(el("div", "top", [el("h2", null, [t("Comments")]), close]));
    var here = threads.filter(isHere);
    var open = here.filter(function (th) { return !th.resolved; }), done = here.filter(function (th) { return th.resolved; });
    var a = button(t("Open") + " " + open.length), b = button(t("Resolved") + " " + done.length);
    a.className = tab === "open" ? "on" : "";
    b.className = tab === "resolved" ? "on" : "";
    a.addEventListener("click", function () { tab = "open"; sendPins(); render(); });
    b.addEventListener("click", function () { tab = "resolved"; sendPins(); render(); });
    var seg = el("div", "seg", [a, b]);
    seg.setAttribute("role", "tablist");
    drawer.appendChild(seg);
    // Author & search filter strip
    var whoWrap = el("div", "dwho");
    // visitors have one once there is a comment of theirs
    var visited = threads.some(function (th) { return (th.comments || []).some(function (c) { return !!c.visitor; }); });
    if (!visited && filterAuthor === "visitors") filterAuthor = "all";
    [["all", t("All")], ["you", t("You")], ["agents", t("Agents")]].concat(visited ? [["visitors", t("Visitors")]] : []).forEach(function (pair) {
      var fb = el("button", filterAuthor === pair[0] ? "on" : "", [pair[1]]);
      fb.type = "button";
      fb.addEventListener("click", function () { filterAuthor = pair[0]; fillDrawer(); });
      whoWrap.appendChild(fb);
    });
    var finp = el("input", "dfilt-in");
    finp.type = "search";
    finp.placeholder = t("Filter comments");
    finp.value = filterText;
    finp.addEventListener("input", function () { filterText = finp.value; fillDrawer(); });
    drawer.appendChild(el("div", "dfilt", [whoWrap, finp]));
    if (link && link.failed) {
      var again = button(t("Try again"));
      again.className = "";
      again.addEventListener("click", function () {
        again.disabled = true;
        fetchList("pull").then(function () { again.disabled = false; });
      });
      drawer.appendChild(el("div", "run", [el("span", "grow", [link.at ? t("Comments on the link can't be read right now. Last read {time}.", { time: clock(link.at) }) : t("Comments on the link can't be read right now.")]), again]));
    }
    var list = el("div", "list"), q = filterText.trim().toLowerCase();
    function passes(th) {
      var cs = th.comments || [];
      if (filterAuthor === "agents" && !cs.some(function (c) { return !!c.agent; })) return false;
      if (filterAuthor === "you" && !cs.some(function (c) { return !c.agent && !c.visitor && (!c.author || c.author === me); })) return false;
      if (filterAuthor === "visitors" && !cs.some(function (c) { return !!c.visitor; })) return false;
      return !q || (whereOf(th) + " " + (th.quote || "")).toLowerCase().indexOf(q) >= 0 ||
        cs.some(function (c) { return (c.text || "").toLowerCase().indexOf(q) >= 0; });
    }
    function item(th, go) {
      var first = th.comments[0] || { text: "" }, replies = th.comments.length - 1;
      var where = el("div", "where", [whereOf(th)]);
      if (th.run && (th.run.state === "working" || th.run.state === "waiting")) where.insertBefore(el("span", "spin"), where.firstChild);
      var meta = [];
      (isHere(th) ? [] : ["v" + th.home]).concat(whoNodes(first), ago(th.created), replies > 0 ? (replies === 1 ? t("1 reply") : t("{n} replies", { n: replies })) : []).forEach(function (x) {
        if (meta.length) meta.push(" · ");
        meta.push(x);
      });
      var it = el("button", "item" + (pop && pop.thread === th.id ? " on" : ""), [where, el("div", "first", [first.text]), el("div", "meta", meta)]);
      it.type = "button";
      it.addEventListener("click", function () { go(th, it); });
      return it;
    }
    var listed = (tab === "open" ? open : done).filter(passes);
    // none is said only once the link's are known
    if (!listed.length && !(link && (link.failed || link.on && !link.at))) list.appendChild(el("div", "empty", [tab === "open" ? t("No comments yet") : t("No resolved comments")]));
    listed.reverse().forEach(function (th) {
      list.appendChild(item(th, function (th, it) {
        var r = it.getBoundingClientRect();
        openCard(th.id, placed[th.id] ? null : { x: r.left - 334, y: r.top });
      }));
    });
    // the other versions' threads, folded: one opens its version, there
    var others = threads.filter(function (th) { return !isHere(th) && !!th.resolved === (tab === "resolved") && passes(th); });
    if (others.length) {
      others.reverse().sort(function (x, y) { return y.home - x.home; });
      var fold = el("button", "others", [t("Other versions ({n})", { n: others.length })]), rest = el("div");
      var chev = document.createElementNS("http://www.w3.org/2000/svg", "svg");
      chev.setAttribute("viewBox", "0 0 24 24");
      chev.setAttribute("aria-hidden", "true");
      chev.innerHTML = SVG.chevron;
      fold.type = "button";
      fold.appendChild(chev);
      others.forEach(function (th) {
        rest.appendChild(item(th, function (th) {
          var box = unsent();
          if (box) box.focus();
          else location.assign(versionURL(th.home) + "#comment=" + th.id);
        }));
      });
      // in place: the list, filled again, would start from its top
      var showRest = function () { rest.hidden = !othersOpen; fold.setAttribute("aria-expanded", String(othersOpen)); };
      fold.addEventListener("click", function () { othersOpen = !othersOpen; showRest(); });
      showRest();
      list.appendChild(fold);
      list.appendChild(rest);
    }
    drawer.appendChild(list);
    pageComposer = composerBox({
      placeholder: t("Comment on the page"), submitWord: t("Comment"),
      onEsc: closeDrawer,
      submit: function (text, toAgent) { return startThread({}, text, toAgent); }
    });
    drawer.appendChild(pageComposer.node);
    if (keep) pageComposer.set(keep);
    if (filterFocus) { finp.focus(); finp.setSelectionRange(finp.value.length, finp.value.length); }
  }

  function render() {
    modeBtn.classList.toggle("on", mode);
    modeBtn.setAttribute("aria-pressed", String(mode));
    listBtn.classList.toggle("on", !!drawer);
    listBtn.setAttribute("aria-expanded", String(!!drawer));
    syncVerBtn();
    var open = threads.filter(function (th) { return isHere(th) && !th.resolved; }).length;
    count.textContent = open ? String(open) : "";
    count.style.display = open ? "" : "none";
    if (drawer) {
      var focused = document.activeElement && drawer.contains(document.activeElement) && document.activeElement.tagName === "TEXTAREA";
      fillDrawer();
      if (focused) pageComposer.ta.focus();
    }
    if (pop && pop.fill) pop.fill();
    Object.keys(roomSends).forEach(function (tid) {
      var th = byId(tid), sid = roomSends[tid];
      if (!th || !th.run) return;
      var st = th.run.state === "waiting" ? "queued" : th.run.state;
      if (roomSendStates[tid] !== st) {
        roomSendStates[tid] = st;
        toPage({ type: "room-send-status", id: sid, state: st, reason: th.run.error || undefined });
        if (st === "done" || st === "failed") delete roomSends[tid];
      }
    });
    if (caReg) caSendThreads();
    if (caReg && caReg.ui) caSendUI();
    if (uiHello) sendUIState();
    sendPins();
    drawPins();
  }

  document.addEventListener("keydown", function (e) {
    if ((mac ? e.metaKey : e.ctrlKey) && !e.shiftKey && !e.altKey && (e.key === "f" || e.key === "F")) {
      e.preventDefault();
      openFindBar();
      return;
    }
    if (e.key === "Escape" && !e.defaultPrevented) {
      if (saving) saving.done(false);
      else if (desktopAsk) desktopAsk.done(false);
      else if (installAsk) installAsk.done();
      else if (renamePop) renamePop.done();
      else if (fAsk) fAsk.done("dismissed");
      else if (cAsk) cAsk.done("dismissed");
      else if (dAsk) dAsk.done("dismissed");
      else if (pAsk) pAsk.done("dismissed");
      else if (devAsk) devAsk.done("dismissed");
      else if (callAsk) callAsk.done("dismissed");
      else if (mAsk) mAsk.done("dismissed");
      else if (perms) perms.done();
      else if (listenBar) stopDict(dict, "viewer_stopped");
      else if (readingBar) toPage({ type: "tts-stop" });
      else if (findBar) closeFindBar();
      else if (moreMenu) closeMoreMenu(true);
      else if (inviteMenu) closeInviteMenu(true);
      else if (verMenu) closeVerMenu(true);
      else if (pop) closePop();
      else if (mode) setMode(false);
      else if (srcDrawer) closeSourceDrawer();
      else if (drawer) closeDrawer();
    }
  });
  addEventListener("resize", function () {
    if (vpWidth > 0) frame.style.width = Math.min(vpWidth, innerWidth) + "px";
    drawPins();
  });

  // -- changes ----------------------------------------------------------
  // stream hears an artifact's events, each a JSON object, at path until it
  // is closed: got has each, up every opening (again: after a loss, so what
  // came meanwhile is asked for), down each loss. It is a WebSocket: a
  // browser keeps six other connections to a host, for all its tabs
  // together, and an EventSource holds one of them. That one is for where
  // no WebSocket gets through (pageStream in the gateway's
  // artifacts_stream.go). runtime.js and shell.js have the same function.
  function stream(path, got, up, down) {
    var conn, timer = 0, wait = 1000, socket = false, lost = false, over = false;
    function address() {
      var u = new URL(C.api + path, location.href);
      u.searchParams.set("t", C.token);
      return u;
    }
    function hear(e) {
      var m;
      try { m = JSON.parse(e.data); } catch (_) { return; }
      if (m && typeof m === "object") got(m);
    }
    function opened() {
      var again = lost;
      lost = false;
      wait = 1000;
      if (up) up(again);
    }
    function gone() {
      if (over) return;
      lost = true;
      if (down) down();
      timer = setTimeout(dial, wait);
      wait = Math.min(wait * 2, 10000);
    }
    function dial() {
      var u = address();
      u.protocol = u.protocol === "https:" ? "wss:" : "ws:";
      try { conn = new WebSocket(u.href); } catch (_) { return events(); }
      conn.onopen = function () { socket = true; opened(); };
      conn.onmessage = hear;
      // one that has opened here will again: it is magpie that is away
      conn.onclose = function () { if (socket) gone(); else events(); };
    }
    function events() {
      if (over) return;
      if (typeof EventSource !== "function") return gone();
      lost = true;
      conn = new EventSource(address().href);
      conn.onopen = opened;
      conn.onmessage = hear;
      conn.onerror = function () { conn.close(); gone(); };
    }
    dial();
    return { close: function () { over = true; clearTimeout(timer); if (conn) conn.close(); } };
  }
  // magpie has version n; true: it is newer than those known. A page that
  // follows its versions reloads itself
  function newer(n) {
    if (!(n > latest)) return false;
    latest = n;
    if (!C.pinned) {
      var prev = shown;
      shown = n;
      if (!pageFollows) hotReload(n, false, prev);
    }
    return true;
  }
  function listen() {
    stream("/shell", function (d) {
      // Sync gave the page another address, and this one is another page's
      if (d.moved) return location.replace(location.href.replace(C.id, d.moved));
      if (d.link && !C.pinned) loadInvite();
      if (newer(d.version) || d.comments || d.link) load();
    }, function (again) {
      // the threads, the newest version and the link, as they are now
      if (!again) return;
      if (!C.pinned) loadInvite();
      load();
    });
  }
  load();
  if (!C.pinned) loadInvite();
  listen();
})
