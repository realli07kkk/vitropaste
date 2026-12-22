const root = document.documentElement;
const page = root.dataset.window;
let en = root.lang === "en-US";
const $ = s => document.querySelector(s);
const panel = $("#panel");
const filters = $("#filters");
const scroller = $("#scroll");
const preview = $("#preview");
const menu = $("#menu");
let openID = 0, menuID = "", menuRequest, frameSent = false, framePending = 0, frameFallback = 0;
let historyDirty = true, loadedOffset = "", loadedDay = "";
const rowMarkup = new WeakMap();
let lastListResponse;
let previewID = "", previewKind = "", previewRequest, dismissTimer;
let markup = null, loupe = null, toolsReady;
let copyFeedback;
let activeRow = null, selectedIndex = 0, category = "all", hiddenQuery = "";
let restoring = false, panelHidden = false, composing = false;
let searchDirty = false, historyRequest = null, queuedEnter = null, scrollFrame = 0;
let preserveSelection = false, restoreRecordFocus = false, followSelection = false;
let renderedQuery = "", pendingNotice = "", checkHistory = false, expectedSelection = "";
const requestQueries = new WeakMap(), requestOffsets = new WeakMap();
let requestSequence = 0;
const requestID = () => String(++requestSequence) + "-" + Date.now();
let selected = "", currentTab = "all", rangeHeight = 106, pendingIndex = null, hoverTimer, debounce, noticeTimer;
const systemTheme = matchMedia("(prefers-color-scheme: dark)");
let followSystem = root.dataset.theme === "auto";
function theme(dark) {
  followSystem = dark == null;
  const effectiveDark = dark ?? systemTheme.matches;
  root.dataset.theme = effectiveDark ? "dark" : "light";
  if (root.dataset.platform === "darwin" || root.dataset.platform === "windows") send({action:"glassTint", dark:effectiveDark});
}
theme(followSystem ? null : root.dataset.theme === "dark");
systemTheme.addEventListener("change", () => { if (followSystem) theme(null); });
function send(message) {
  if (openID) message.openID = openID;
  if (menu && menuID && !message.id) message.id = menuID;
  if (window.chrome?.webview) window.chrome.webview.postMessage(message);
  else window.webkit?.messageHandlers.vitropaste.postMessage(JSON.stringify(message));
}
// 脚本就绪和内容可显示是两个时刻。每次打开最多发一次布局完成通知。
function frameReady() {
  if (!openID || frameSent || framePending || panelHidden) return;
  const token = openID;
  const notify = () => {
    if (token !== openID || frameSent) return;
    cancelAnimationFrame(framePending);
    clearTimeout(frameFallback);
    framePending = 0;
    if (panelHidden || (menu && menu.inert)) return;
    if (panel && (historyDirty || !currentResults())) return;
    if (menu || (preview && !panel)) syncGeometry();
    frameSent = true;
    send({action:"frameReady"});
  };
  framePending = requestAnimationFrame(notify);
  // 隐藏的 WebView 可能暂停 rAF，已经完成布局时不必等到原生超时。
  frameFallback = setTimeout(notify, 32);
}
function clearMenu() {
  menuRequest?.abort();
  menuRequest = null;
  menu.inert = true;
  menu.replaceChildren();
  if ($("#confirm").open) $("#confirm").close("cancel");
}
async function loadMenu() {
  clearMenu();
  if (!menuID || !openID) return;
  const request = new AbortController();
  menuRequest = request;
  try {
    const doc = await readDocument(menu.dataset.source, request.signal);
    if (request !== menuRequest) return;
    const nav = doc.querySelector(".menu");
    if (!nav || nav.dataset.id !== menuID) { send({action:"close"}); return; }
    menu.replaceChildren(nav);
    menu.inert = false;
    frameReady();
  } catch {
    if (request === menuRequest) send({action:"close"});
  }
}
function toast(text) {
  clearTimeout(noticeTimer);
  const notice = $("#notice");
  notice.textContent = text;
  noticeTimer = setTimeout(() => notice.textContent = "", 5000);
}
function transferStage({Action,Stage}) {
  const moves = en ? ["Checking destination","Copying and verifying","Switching storage"] : ["检查目标目录","复制并校验数据","切换数据目录"];
  const steps = {
    export: en ? ["Preparing snapshot","Packing backup","Writing backup"] : ["准备数据库快照","打包备份","写入备份文件"],
    import: en ? ["Unpacking and verifying","Preparing history","Switching history"] : ["解包并校验","准备历史库","切换历史库"],
    legacy: en ? ["Reading old history","Merging history","Switching history"] : ["读取旧历史","合并历史","切换历史库"],
    move: moves, resetLocation: moves
  }[Action];
  if (!steps?.[Stage-1]) return;
  const progress = document.createElement("span");
  progress.className = "transfer-step";
  progress.dataset.step = Stage;
  progress.textContent = Stage+" / "+steps.length+" · "+steps[Stage-1]+"…";
  clearTimeout(noticeTimer);
  $("#notice").replaceChildren(progress);
}
function updateTooltips() {
  if (!panel) return;
  const pause = panel.querySelector('[data-action="pause"]');
  pause.title = pause.getAttribute("aria-pressed") === "true" ? pause.dataset.resume : pause.getAttribute("aria-label");
  const favorites = filters.querySelector('[data-action="toggleFavorites"]');
  favorites.setAttribute("aria-pressed", String(filters.tab.value === "favorite"));
  const chip = filters.querySelector(".category-clear");
  const categories = en ? {text:"Text",image:"Images",link:"Links",files:"Files"} : {text:"文本",image:"图片",link:"链接",files:"文件"};
  const label = categories[filters.tab.value];
  chip.hidden = !label;
  chip.textContent = label || "";
  chip.title = label ? (en ? "Clear category: " : "清除类别：") + label : "";
  chip.setAttribute("aria-label", chip.title);
  const group = filters.group;
  const clearGroup = filters.querySelector(".group-clear:not(.category-clear)");
  const groupName = group.selectedOptions[0]?.textContent.trim() || "";
  clearGroup.hidden = !group.value;
  clearGroup.textContent = groupName;
  clearGroup.title = en ? "Clear group: " + groupName : "清除分组：" + groupName;
  clearGroup.setAttribute("aria-label", clearGroup.title);
  const clearSearch = filters.querySelector(".search-clear");
  if (clearSearch) clearSearch.hidden = !filters.q.value;
  group.title = [group.getAttribute("aria-label"), group.selectedOptions[0]?.textContent.trim()].filter(Boolean).join(" · ");
}
// 复制成功沿用 historyChanged 的请求编号。使用记录 ID 重新定位，防止刷新、重排后标错行。
function clearCopyFeedback() {
  if (!copyFeedback) return;
  clearTimeout(copyFeedback.timer);
  copyFeedback.button?.classList.remove("copy-confirmed");
  copyFeedback = null;
}
function showCopyFeedback() {
  const f = copyFeedback;
  if (!f?.timer || f.id !== selected || !currentResults()) return;
  const button = f.description ?
    preview.querySelector('.vision-detail[data-vision-index="'+f.index+'"] [data-mode=description]') :
    activeRow?.querySelector('[data-action=copy][data-plain="'+f.plain+'"]');
  if (button && button !== f.button) {
    f.button = button;
    button.classList.add("copy-confirmed");
  }
}
function applyOpenFilters() {
  if (panel.dataset.category !== "preserve") category = panel.dataset.category;
  const favorite = panel.dataset.range === "favorite" || (panel.dataset.range === "preserve" && currentTab === "favorite");
  filters.tab.value = favorite ? "favorite" : category;
  if (panel.dataset.group !== "preserve") filters.group.value = panel.dataset.group.replace(/^group:/,"").replace(/^all$/,"");
  if (filters.group.selectedIndex < 0) filters.group.value = "";
  currentTab = filters.tab.value;
}
// 首次列表请求不依赖原生 visible 消息与页面加载的先后顺序。
if (panel) applyOpenFilters();
updateTooltips();
function closePreview(cancelHover = true) {
  if (loupe) stopLoupe();
  markup?.close();
  if (cancelHover) clearTimeout(hoverTimer);
  clearTimeout(dismissTimer);
  dismissTimer = null;
  previewRequest?.abort();
  previewRequest = null;
  previewID = previewKind = "";
  endReveal();
  if (panel) {
    preview.hidden = true;
    preview.replaceChildren();
  }
}
async function loadPreview(imageIndex) {
  if (markup) return;
  previewRequest?.abort();
  const controller = new AbortController();
  previewRequest = controller;
  try {
    const query = new URLSearchParams({id:previewID});
    const doc = await readDocument("/fragments/preview?" + query, controller.signal);
    if (controller.signal.aborted || preview.querySelector(".vision-editor:not([hidden])")) return;
    if (doc.querySelector("[data-preview-id]")?.dataset.previewId !== previewID) { closePreview(); return; }
    endReveal();
    stopLoupe();
    preview.replaceChildren(...doc.body.childNodes);
    preview.hidden = false;
    if (copyFeedback?.description) showCopyFeedback();
    if (imageIndex!==undefined) {
      const detail = preview.querySelector(`.vision-detail[data-vision-index="${imageIndex}"]`);
      detail?.scrollIntoView({block:"nearest"});
    }
    decorate();
  } catch (err) {
    if (!controller.signal.aborted) { closePreview(); toast(en ? "Preview unavailable" : "暂时无法预览"); }
  }
}
function openPreview(id, kind = "manual", imageIndex) {
  if (!panel || !id || !currentResults()) return;
  const row = rowByID(id);
  if (row?.dataset.previewable !== "true" || !visibleRow(row)) return;
  closePreview();
  pick(id);
  previewID = id;
  previewKind = kind;
  send({action:"selectPreview", id});
  loadPreview(imageIndex);
}
function scheduleDismiss() {
  if (previewKind === "hover" && !dismissTimer) dismissTimer = setTimeout(() => closePreview(false), 240);
}
function keepPreview() {
  clearTimeout(dismissTimer);
  dismissTimer = null;
}
function receive({name,payload}) {
  if (name === "visible" || name === "hidden") {
    clearCopyFeedback();
    if (markup) closePreview();
    cancelAnimationFrame(framePending);
    framePending = 0;
    clearTimeout(frameFallback);
    frameSent = false;
    openID = name === "visible" ? payload?.openID || 0 : 0;
    if (menu) {
      menuID = name === "visible" ? payload?.id || "" : "";
      if (menuID) loadMenu();
      else clearMenu();
    } else if (!panel && !preview && name === "visible") frameReady();
  }
  if (panel && ["historyChanged","preferencesChanged","groupsChanged"].includes(name)) historyDirty = true;
  if (name === "liveBackdrop") root.dataset.liveBackdrop = String(payload === true);
  if (name === "glassStyle") root.dataset.glassStyle = payload;
  if (name === "appearance") theme(payload);
  if (name === "notice") toast(String(payload));
  if (name === "markupResult") markup?.result(payload);
  if (name === "transferStage") transferStage(payload);
  if (name === "transferBusy") {
    const commands = ["export","import","move","legacy"];
    for (const form of document.querySelectorAll("form[data-command]")) {
      if (!commands.includes(form.dataset.command)) continue;
      form.setAttribute("aria-busy",String(payload));
      for (const control of form.elements) control.disabled = payload;
    }
    for (const b of document.querySelectorAll("[data-action=resetLocation],[data-action=clear],[data-action=finish],[data-action=collectLogs]")) b.disabled = payload;
    if (payload) {
      clearTimeout(noticeTimer);
      $("#notice").textContent = en ? "Working on your data…" : "正在处理数据…";
    }
    else toast(en ? "Data operation finished" : "数据操作已结束");
  }
  if (name === "visionEditResult" && panel) {
    const editor = [...preview.querySelectorAll(".vision-editor")].find(el => el.dataset.request === payload.RequestID && payload.RequestID);
    if (!editor) return;
    delete editor.dataset.request;
    const input = editor.querySelector("textarea");
    input.readOnly = false;
    editor.querySelectorAll("button").forEach(b => b.disabled = false);
    if (payload.Notice) {
      editor.querySelector("output").textContent = payload.Notice;
      input.focus();
    } else {
      const detail = editor.closest(".vision-detail");
      detail.querySelector(".vision-text").textContent = input.value.trim();
      setEditor(detail,false);
    }
  }
  if (name === "visionChanged") {
    if (page === "preference" && payload.RequestID && $("#vision-status")?.dataset.testing === payload.RequestID) resetVisionTest(payload.Notice);
    if (panel) {
      if (payload.Notice && panelHidden) pendingNotice = payload.Notice;
      else if (payload.Notice) toast(payload.Notice);
      if (payload.ID) receive({name:"historyChanged"});
    }
  }
  if (["pastePermission","permissionResult","pasteDenied"].includes(name)) {
    const path = (en ? "System Settings → Privacy & Security → " : "系统设置 → 隐私与安全性 → ") + payload.pane;
    const denied = en ? `Targeted paste is not enabled for this copy of VitroPaste. Check ${path}.` : `当前版本的 VitroPaste 尚未获得粘贴授权。请查看「${path}」。`;
    const recovery = en ? `If the switch is already on, quit and reopen VitroPaste. If it still fails, remove the old entry and use + to add ${payload.bundlePath}.` : `若开关已打开，请先退出并重开 VitroPaste。仍无法粘贴时，移除列表中的旧条目，再点「＋」添加 ${payload.bundlePath}。`;
    const message = payload.granted ? (en ? "Targeted paste is allowed." : "已允许向目标应用粘贴。") : denied + " " + recovery;
    document.querySelectorAll(".permission-state").forEach(el => el.textContent = message);
    if (name === "pasteDenied") {
      toast(denied);
      const button = document.createElement("button");
      button.dataset.action = "permission";
      button.textContent = en ? "Open settings" : "打开授权设置";
      $("#notice").append(" ",button);
    }
    if (name === "permissionResult") toast(payload.granted ? message : payload.settingsOpened
      ? (en ? `Opened ${path}.` : `已打开「${path}」。`)
      : message);
  }
  if (name === "shortcutStatus") {
    shortcutStatus = payload || {};
    renderShortcutStatus();
  }
  if (name === "pluginsChanged" && $("#plugins")) htmx.ajax("GET","/fragments/plugins",{target:"#plugins",swap:"innerHTML"});
  if (name === "navigation") navigate(payload);
  if (name === "chosen") {
    if (payload.field === "pluginFolder" && page === "preference") {send({action:"pluginDirectory",path:payload.path});return;}
    const input=document.getElementById(payload.field);
    if (input?.closest("#settings-panel")) selectPreferenceTab($("#settings-tab"));
    if (input) {input.value=payload.path;const group=input.closest("details");if (group) group.open=true;}
  }
  if (name === "release" && page === "update") {
    const release = $("#release");
    release.textContent = payload.message;
    release.closest("section").scrollTop = 0;
    $('[data-action="checkUpdate"]').disabled = payload.busy;
    $('[data-action="downloadUpdate"]').hidden = !payload.available;
    $('[data-action="installUpdate"]').hidden = !payload.path;
    $('[data-action="skipUpdate"]').hidden = !payload.available;
  }
  if (name === "paused" && panel) {
    const button = $('[data-action="pause"]');
    button.setAttribute("aria-pressed", String(payload));
    updateTooltips();
  }
  if (name === "openPreview") openPreview(payload);
  if (name === "hidden" && panel) {
    panelHidden = true;
    lastListResponse = null;
    clearTimeout(noticeTimer);
    $("#notice").replaceChildren();
    $("#selection-status").textContent = "";
    hiddenQuery = queryKey();
    if (historyRequest) {
      historyDirty = true;
      window.htmx?.trigger($("#history"), "htmx:abort");
      historyRequest = null;
    }
    clearTimeout(debounce);
    cancelAnimationFrame(scrollFrame);
    scrollFrame = 0;
    pendingIndex = null;
    checkHistory = restoring = preserveSelection = composing = false;
    clearGlint();
    closePreview();
    if ($("#confirm").open) $("#confirm").close("cancel");
  }
  if (name === "visible" && preview) endReveal();
  if (name === "hidden" || name === "selection") { stopRecording(true, true); endReveal(); queuedEnter = null; }
  if (name === "preferencesChanged") {
    const c = payload.clipboard;
    if (page === "preference" || page === "onboarding") {
      document.querySelectorAll("[data-setting]").forEach(el=>{
        const value=el.dataset.setting.split(".").reduce((obj,k)=>obj?.[k],payload);
        if(value===undefined)return;
        if(el.classList.contains("shortcut-recorder")){if(el!==activeRecorder)renderShortcut(el,String(value||""));}
        else if(el.type==="checkbox")el.checked=value;
        else if(el.type==="radio")el.checked=el.value===value;
        else if(el.dataset.glassTint)el.value=value;
        else if(document.activeElement!==el)el.value=Array.isArray(value)?value.filter(a=>!el.dataset.setting.startsWith("clipboard.content.itemAction")||a!=="star").join("\n"):value;
      });
      syncShortcutSummaries(payload);
      syncDisplaySettings();
      syncGlassControls();
    }
    if (panel) {
      clearTimeout(hoverTimer);
      Object.assign(panel.dataset, {
        focus:c.search.defaultFocus, clear:c.search.clearOnHide, top:c.window.scrollToTopOnOpen,
        range:c.window.selectRangeOnOpen, category:c.window.selectCategoryOnOpen, group:c.window.selectGroupOnOpen,
        click:c.content.autoPaste, middle:c.content.middleClick,
        hoverImage:c.preview.imageHoverEnabled, delay:c.preview.hoverDelayMs, space:c.preview.spaceEnabled
      });
      refresh();
    }
    if (previewID) closePreview();
    else if (preview && !panel) { endReveal(); htmx.trigger(document.body,"selection"); }
    if (payload.appearance.language !== root.lang) {
      if (page === "preference") reloadPreferences();
      else updateLanguage(payload.appearance.language).catch(()=>toast(en?"Unable to load local data":"读取本地数据失败"));
    }
  }
  if (name === "changed" && page === "preference") reloadPreferences();
  if (name === "groupsChanged" && filters) {
    const saved=filters.group.value;
    readDocument("/").then(doc=>{
      panel.dataset.offline = doc.querySelector("#panel").dataset.offline;
      filters.group.replaceChildren(...doc.querySelector("[name=group]").children);
      if ([...filters.group.options].some(o=>o.value===saved)) filters.group.value=saved;
      updateTooltips();
      refresh(true);
    }).catch(()=>toast(en?"Unable to load groups":"读取分组失败"));
  }
  if (name === "changed" && $("#menu")) send({action:"close"});
  if (name === "visible" && panel) {
    panelHidden = false;
    lockPointer(true);
    applyOpenFilters();
    if (pendingNotice) { toast(pendingNotice); pendingNotice = ""; }
    else if (panel.dataset.offline) toast(en ? "Storage offline. Temporary history is in the default folder. See Backups & storage." : "原目录暂不可用，新增记录保存在默认目录。详情见偏好设置中的备份与数据位置。");
    const key = queryKey();
    const reset = panel.dataset.top === "true" || searchDirty || hiddenQuery !== key;
    const offset = reset ? "0" : filters.offset.value;
    const reuse = !historyDirty && !searchDirty && renderedQuery === key && loadedOffset === offset &&
      loadedDay === new Date().toDateString() && !historyRequest;
    if (reset && reuse) {
      scroller.scrollTop = 0;
      pick(scroller.querySelector(".record")?.dataset.id || "");
    } else if (reset) resetList();
    else if (selected && !visibleRow(activeRow)) {
      restoring = true;
      filters.offset.value = String(Math.max(0,selectedIndex-6));
    }
    if (!reuse) {
      // 原生兜底显示时也不能把旧查询或遮盖前的内容暴露给下一次打开。
      $("#history").hidden = true;
      renderedQuery = "";
    }
    if (reuse && !restoring) frameReady();
    else if (!historyRequest || requestQueries.get(historyRequest) !== key || requestOffsets.get(historyRequest) !== filters.offset.value) {
      refresh();
    }
    updateTooltips();
    if (panel.dataset.focus === "true") focusSearch();
    else if (document.activeElement !== scroller) scroller.focus({preventScroll:true});
  }
  if (name === "hidden" && filters && panel.dataset.clear==="true" && filters.q.value) { filters.q.value=""; updateTooltips(); }
  if (name === "historyChanged" && panel) {
    clearTimeout(hoverTimer);
    if (panelHidden || searchDirty) return;
    if (copyFeedback && !copyFeedback.timer && payload === copyFeedback.token && currentResults()) {
      copyFeedback.timer = setTimeout(clearCopyFeedback,1500);
      showCopyFeedback();
      $("#selection-status").textContent = en ? "Copied" : "已复制";
    }
    endReveal();
    if (queuedEnter && queuedEnter === historyRequest) {
      // 等当前查询完成后复查同一条件和选中 ID，避免刷新吞键或改贴别的记录。
      checkHistory = true;
      return;
    }
    if (selected && !activeRow) preserveSelection = true;
    if (previewID && preview.querySelector(".vision-detail") && !preview.querySelector(".vision-editor:not([hidden])")) loadPreview();
  }
  window.htmx?.trigger(document.body,name,{value:payload});
}
window.addEventListener("vitropaste", e => receive(e.detail));
window.chrome?.webview?.addEventListener("message", e => receive(e.data));
const preferenceTabs = [...document.querySelectorAll(".preference-tabs [role=tab]")];
function selectPreferenceTab(selectedTab) {
  for (const tab of preferenceTabs) {
    const active = tab === selectedTab;
    tab.setAttribute("aria-selected", String(active));
    tab.tabIndex = active ? 0 : -1;
    document.getElementById(tab.getAttribute("aria-controls")).hidden = !active;
  }
}
preferenceTabs.forEach((tab, index) => {
  tab.addEventListener("click", () => selectPreferenceTab(tab));
  tab.addEventListener("keydown", event => {
    if (event.altKey || event.metaKey || event.ctrlKey) return;
    const count = preferenceTabs.length;
    const next = {
      ArrowLeft: (index + count - 1) % count, ArrowRight: (index + 1) % count,
      Home: 0, End: count - 1
    }[event.key];
    if (next === undefined) return;
    event.preventDefault();
    selectPreferenceTab(preferenceTabs[next]);
    preferenceTabs[next].focus();
  });
});
const openArgs=new URLSearchParams(location.search).get("open");
if(openArgs!==null){const nums=openArgs.split(",");document.querySelectorAll("details").forEach((d,i)=>d.open=nums.includes(String(i)));}
function reloadPreferences() {
  const section = $(".dialog-page section");
  sessionStorage.setItem("prefScroll", String(section?.scrollTop || 0));
  const open = [...document.querySelectorAll("details")].flatMap((d,i) => d.open ? [i] : []);
  location.replace(location.pathname + "?open=" + open.join(","));
}
if (page === "preference" && sessionStorage.getItem("prefScroll")) {
  $(".dialog-page section").scrollTop = Number(sessionStorage.getItem("prefScroll"));
  sessionStorage.removeItem("prefScroll");
}
// 两端都通过 WebView 的本地资源处理器加载片段。
function readDocument(path, signal) {
  return new Promise((resolve,reject)=>{
    const request = new XMLHttpRequest();
    request.open("GET",path);
    request.onload=()=> {
      if(request.status!==200){reject(new Error("Local request failed"));return;}
      resolve(new DOMParser().parseFromString(request.responseText,"text/html"));
    };
    request.onerror=request.onabort=()=>reject(new Error("Local request interrupted"));
    signal?.addEventListener("abort",()=>request.abort(),{once:true});
    request.send();
  });
}
async function updateLanguage(language) {
  const doc = await readDocument(location.pathname);
  if (doc.documentElement.lang !== language) return;
  root.lang = language;
  en = language === "en-US";
  for (const selector of [".dialog-page header button",".dialog-page footer button","#filters option","h1",".window-title"]) {
    const translations = doc.querySelectorAll(selector);
    document.querySelectorAll(selector).forEach((node,i) => {
      if (translations[i]) node.textContent = translations[i].textContent;
    });
  }
  if(filters){
    $("#markup").replaceWith(doc.querySelector("#markup"));
    for (const button of panel.querySelectorAll(".toolbar button")) {
      const source = doc.querySelector(`.toolbar [data-action="${button.dataset.action}"]`);
      for (const attr of ["aria-label", "title", "data-resume"]) {
        if (source?.hasAttribute(attr)) button.setAttribute(attr, source.getAttribute(attr));
      }
    }
    for(const el of filters.elements) {
      const source=doc.querySelector(`#filters [name="${el.name}"]`);
      for(const attr of ["aria-label","placeholder"]){
        if(source?.hasAttribute(attr))el.setAttribute(attr,source.getAttribute(attr));
      }
    }
    updateTooltips();
  }
  const dialog=$("#confirm");
  if(!dialog.open) dialog.replaceChildren(...doc.querySelector("#confirm").childNodes);
  if (!panel && $(".dialog-page")) {
    stopRecording(true, true);
    $(".dialog-page").replaceChildren(...doc.querySelector(".dialog-page").childNodes);
    htmx.process($(".dialog-page"));
    initShortcutRecorders();
  }
  if (menu) loadMenu();
  else if (preview && !panel) htmx.trigger(document.body,"selection");
  if(panel) refresh();
}
function queryKey() {
  return JSON.stringify([filters.q.value, filters.tab.value, filters.group.value]);
}
function currentResults() {
  return !panelHidden && !searchDirty && renderedQuery === queryKey();
}
function focusSearch() {
  if (document.activeElement === filters.q) send({action:"editBegin"});
  else filters.q.focus({preventScroll:true});
}
function rowByID(id) {
  return id ? scroller.querySelector('.record[data-id="' + CSS.escape(id) + '"]') : null;
}
function visibleRow(row) {
  if (!row?.isConnected) return false;
  const r = row.getBoundingClientRect(), view = scroller.getBoundingClientRect();
  // 只有边缘露出时仍不能辨认内容。兼容自定义行高大于视口的记录。
  return Math.min(r.bottom,view.bottom) - Math.max(r.top,view.top) >= Math.min(32,r.height,view.height) && r.height > 0;
}
function activateRow(row, active) {
  row.classList.toggle("selected",active);
  row.setAttribute("aria-current",String(active));
  row.querySelector(".record-actions").inert = !active;
  if (row.dataset.kind==="files") row.querySelectorAll(".vision-chip").forEach(button => button.inert = !active);
}
function pick(id, row = rowByID(id), updateMask = true) {
  if (id === selected && activeRow === row) {
    if (row) selectedIndex = Number(row.dataset.index);
    return;
  }
  if (id !== selected) {
    if (copyFeedback) clearCopyFeedback();
    endReveal();
    if (previewKind === "hover") closePreview(false);
  }
  if (glintTarget !== row) clearGlint();
  if (activeRow?.isConnected) {
    if (activeRow.contains(document.activeElement)) scroller.focus({preventScroll:true});
    activateRow(activeRow,false);
  }
  selected = id || "";
  activeRow = row;
  if (row) {
    selectedIndex = Number(row.dataset.index);
    activateRow(row,true);
  }
  if (previewKind === "manual" && previewID !== selected) {
    if (row?.dataset.previewable === "true" && row.dataset.masked !== "true") {
      // 方向键可能将选中行带出视口，先定位再为新记录加载预览。
      focusRecord(row);
      openPreview(selected);
    } else closePreview();
  }
  if (updateMask) updateScrollMask();
}
function resetList() {
  clearCopyFeedback();
  $("#selection-status").textContent = "";
  checkHistory = false;
  expectedSelection = "";
  renderedQuery = "";
  clearTimeout(debounce);
  pendingIndex = null;
  closePreview();
  searchDirty = preserveSelection = restoring = false;
  scroller.scrollTop = 0;
  filters.offset.value = "0";
  pick("");
  selectedIndex = 0;
}
function refresh(reset=false) {
  if (!filters) return;
  if (reset) resetList();
  window.htmx?.trigger(document.body,"refreshHistory");
}
let lastMaskAbove = null, lastMaskBelow = null, lastFadeTop = "", lastFadeBottom = "", lastScrollerWidth = 0;
function updateScrollMask() {
  const above = scroller.scrollTop > 1, below = scroller.scrollHeight-scroller.clientHeight-scroller.scrollTop > 1;
  let top = 18, bottom = 24;
  if (activeRow?.isConnected) {
    const r = activeRow.getBoundingClientRect(), view = scroller.getBoundingClientRect();
    if (r.bottom > view.top && r.top < view.bottom) {
      top = Math.min(top,Math.max(0,r.top-view.top-6));
      bottom = Math.min(bottom,Math.max(0,view.bottom-r.bottom-6));
    }
  }
  const fadeTop = (above ? top : 0)+"px", fadeBottom = (below ? bottom : 0)+"px";
  if (fadeTop !== lastFadeTop) { scroller.style.setProperty("--fade-top",fadeTop); lastFadeTop = fadeTop; }
  if (fadeBottom !== lastFadeBottom) { scroller.style.setProperty("--fade-bottom",fadeBottom); lastFadeBottom = fadeBottom; }
  if (above !== lastMaskAbove) { scroller.toggleAttribute("data-above",above); lastMaskAbove = above; }
  if (below !== lastMaskBelow) { scroller.toggleAttribute("data-below",below); lastMaskBelow = below; }
}
// 先统一测量再折叠，保留收藏、AI 和更多，其他动作仍可由菜单访问。
function fitActions(fresh) {
  // 复用的行在宽度不变时已正确折叠，只测量本次插入或替换的操作区。
  const sameWidth = fresh && lastScrollerWidth === scroller.clientWidth;
  if (sameWidth && !fresh.length) return;
  lastScrollerWidth = scroller.clientWidth;
  const actions = sameWidth ? fresh : scroller.querySelectorAll(".record-actions");
  if (!sameWidth) for (const b of scroller.querySelectorAll(".record-actions > [hidden]")) b.hidden = false;
  const hidden = [];
  for (const group of actions) {
    const available = group.closest(".meta").clientWidth - 104;
    let width = group.getBoundingClientRect().width;
    if (width <= available) continue;
    for (const b of [...group.children].reverse()) {
      if (width <= available) break;
      if (b.matches('[data-action=menu],.favorite-toggle,.vision-button')) continue;
      width -= b.getBoundingClientRect().width + 2;
      hidden.push(b);
    }
  }
  for (const b of hidden) b.hidden = true;
}
if (scroller) new ResizeObserver(()=>{
  glintRect = null;
  updateScrollMask();
  if (scroller.clientWidth !== lastScrollerWidth) fitActions();
}).observe(scroller);
function layout(fresh) {
  const r=$(".range");if(!r||!scroller)return;
  const total=Number(r.dataset.total),offset=Number(r.dataset.offset),cards=[...r.querySelectorAll(".record")];
  rangeHeight=Number(r.dataset.height);
  r.style.setProperty("--row-height",rangeHeight+"px");r.style.setProperty("--lines",r.dataset.lines);
  r.style.setProperty("--image-height",r.dataset.imageHeight+"px");
  r.querySelector(".before").style.height=offset*rangeHeight+"px";
  r.querySelector(".after").style.height=Math.max(0,total-offset-cards.length)*rangeHeight+"px";
  cards.forEach((row,i) => {
    const index = String(offset+i);
    if (row.dataset.index !== index) row.dataset.index = index;
  });
  const original = selected;
  const previousIndex = selectedIndex;
  const next = pendingIndex === null ? null : cards[pendingIndex-offset];
  const same = cards.find(row => row.dataset.id === original);
  const fallback = cards[Math.max(0,Math.min(cards.length-1,previousIndex-offset))];
  if (original && (!same || (same.dataset.masked === "true" && activeRow?.dataset.masked !== "true") ||
      (same.hasAttribute("data-sensitive") && !activeRow?.hasAttribute("data-sensitive")))) {
    $("#selection-status").textContent = "";
    if (!next && previewID === original) closePreview();
  }
  const active = next || same || ((preserveSelection && original && !restoring) ? null : fallback);
  // 同一条记录替换节点时先恢复选中外观，再测量。避免先布局隐藏态再移入按钮。
  if (active && active !== activeRow && active.dataset.id === original) active.classList.add("selected");
  fitActions(fresh);
  if (original && !same && !next && queuedEnter) {
    queuedEnter = null;
    toast(en ? "Results changed. Check the selection and press again." : "结果已更新，请确认选中记录后再按一次。");
  }
  // 只对当前行已确认的变化做反馈；首次出现和虚拟滚动换页不播放。
  if (active && activeRow && active !== activeRow && active.dataset.id === original && !reducedMotion.matches) {
    for (const [field,action] of [["favorite","favorite"],["pinned","pin"]]) {
      if (active.dataset[field] !== activeRow.dataset[field]) {
        active.querySelector('[data-action="'+action+'"]')?.classList.add("action-changed");
      }
    }
    if (active.dataset.kind === "image" || active.dataset.kind === "files") {
      const ai = active.querySelector(".record-actions .vision-button");
      if (ai && ai.dataset.action !== activeRow.querySelector(".record-actions .vision-button")?.dataset.action) {
        ai.classList.add("action-changed");
      }
    }
  }
  pick(active?.dataset.id || (preserveSelection && total ? original : ""),active || null,false);
  if (copyFeedback?.timer) showCopyFeedback();
  if (active && (restoring || next || (original && !same) || (followSelection && selectedIndex !== previousIndex))) focusRecord(active);
  else if (restoreRecordFocus && document.activeElement === document.body) {
    (active || scroller).focus({preventScroll:true});
  }
  followSelection = restoring = restoreRecordFocus = preserveSelection = false;
  pendingIndex = null;
  updateScrollMask();
}
// 同页后台刷新复用原样返回的记录。只比较服务端模板，保留本地焦点、选中和指针状态。
// 文件缩略图和站点图标的 URL 可能不变而资源已变，这两类仍需重新加载。
function patchRows(xhr) {
  const current = $("#history > .range");
  if (!current || !xhr.responseText || !currentResults() || loadedOffset !== requestOffsets.get(xhr) ||
      !current.querySelector(".record")) return false;
  // 只弱引用上一份已显示响应，不延长剪贴板内容的生命周期。回收后仍走逐行比对。
  if (lastListResponse?.deref()?.responseText === xhr.responseText) return [];
  const template = document.createElement("template");
  template.innerHTML = xhr.responseText;
  const next = template.content.firstElementChild;
  if (!next?.matches(".range") || !next.querySelector(".record") || current.dataset.offset !== next.dataset.offset) return false;
  const old = new Map([...current.querySelectorAll(".record")].map(row=>[row.dataset.id,row]));
  const changed = [];
  let previous = current.querySelector(".before");
  for (const fresh of next.querySelectorAll(".record")) {
    const id = fresh.dataset.id, prior = old.get(id);
    const html = fresh.outerHTML;
    const reuse = prior && rowMarkup.get(prior) === html && !fresh.querySelector(".file-thumbnail,.semantic-icon[src]") &&
      !(fresh.dataset.kind === "files" && fresh.querySelector(".record-image"));
    const row = reuse ? prior : fresh;
    if (!reuse) {
      rowMarkup.set(row,html);
      changed.push(row.querySelector(".record-actions"));
    }
    if (row !== previous.nextElementSibling) previous.after(row);
    if (prior && !reuse) prior.remove();
    old.delete(id);
    previous = row;
  }
  for (const stale of old.values()) stale.remove();
  Object.assign(current.dataset,next.dataset);
  glintRect = null;
  return changed;
}
document.addEventListener("htmx:beforeSwap", e => {
  if (e.detail.target.id !== "history") return;
  if (e.detail.xhr !== historyRequest || panelHidden || searchDirty || requestQueries.get(e.detail.xhr) !== queryKey()) {
    e.detail.shouldSwap = false;
    return;
  }
  restoreRecordFocus = !!document.activeElement.closest(".record");
  followSelection = !markup && (restoreRecordFocus || previewKind === "manual") && visibleRow(activeRow);
  const changed = e.detail.shouldSwap && patchRows(e.detail.xhr);
  if (changed) {
    e.detail.shouldSwap = false;
    if (changed.length) decorate();
    finishHistory(e.detail.xhr,changed);
  }
});
document.addEventListener("htmx:beforeRequest", e => {
  if (e.detail.target.id === "history") {
    historyRequest = e.detail.xhr;
    requestQueries.set(historyRequest,queryKey());
    requestOffsets.set(historyRequest,filters.offset.value);
    queuedEnter = null;
  }
});
document.addEventListener("htmx:afterRequest", e => {
  if (e.detail.xhr === historyRequest) {
    historyRequest = null;
    if (e.detail.failed) historyFailure();
  }
});
function historyFailure() {
  historyDirty = true;
  closePreview();
  $("#selection-status").textContent = "";
  checkHistory = false;
  queuedEnter = null;
  restoring = preserveSelection = false;
  pendingIndex = null;
  searchDirty = true;
}
for (const name of ["htmx:sendError","htmx:timeout"]) {
  document.addEventListener(name, e => {
    if(e.detail.target?.id==="history" && e.detail.xhr===historyRequest) historyFailure();
  });
}
document.addEventListener("htmx:afterSwap", e => {
  if (e.detail.target.id === "history") {
    for (const row of e.detail.target.querySelectorAll(".record")) rowMarkup.set(row,row.outerHTML);
  }
  decorate();
  if(e.detail.target.id==="plugins"){initShortcutRecorders();renderShortcutStatus();}
  if (e.detail.target === preview && !panel) frameReady();
  if (e.detail.target.id === "history") finishHistory(e.detail.xhr);
});
function finishHistory(xhr,fresh) {
  $("#history").hidden = false;
  // 文件和站点图标可能原址更新，即使模板字节相同也必须再次装载。
  lastListResponse = typeof WeakRef === "function" && !scroller.querySelector('.record[data-kind="files"],img.semantic-icon')
    ? new WeakRef(xhr) : null;
  historyDirty = checkHistory;
  loadedOffset = requestOffsets.get(xhr);
  loadedDay = new Date().toDateString();
  renderedQuery = requestQueries.get(xhr);
  layout(fresh);
  frameReady();
  if (previewID && rowByID(previewID)?.dataset.previewable !== "true") closePreview();
  const queued = queuedEnter === xhr;
  if (queued) queuedEnter = null;
  if (checkHistory && currentResults()) {
    checkHistory = false;
    const id = selected, key = renderedQuery;
    queueMicrotask(() => {
      if (!currentResults() || queryKey() !== key || historyRequest) return;
      refresh();
      if (queued && id && id === selected) {
        queuedEnter = historyRequest;
        expectedSelection ||= id;
      }
    });
  } else if (queued && currentResults() && xhr === historyRequest) {
    const expected = expectedSelection;
    expectedSelection = "";
    if (!expected || selected === expected) executeKey("Enter");
    else toast(en ? "Results changed. Check the selection and press again." : "结果已更新，请确认选中记录后再按一次。");
  }
}
document.addEventListener("htmx:responseError",()=>toast(en?"Unable to load local data":"读取本地数据失败"));
filters?.addEventListener("submit",e=>{e.preventDefault();if(!composing)refresh(true);});
function scheduleSearch(delay=100) {
  searchDirty = true;
  queuedEnter = null;
  clearTimeout(debounce);
  closePreview();
  updateTooltips();
  if (!composing) debounce=setTimeout(()=>refresh(true),delay);
}
function changeFilters() {
  queuedEnter = null;
  currentTab = filters.tab.value;
  updateTooltips();
  refresh(true);
}
filters?.q.addEventListener("compositionstart",()=>{
  composing = true;
  closePreview();
  queuedEnter = null;
  searchDirty = true;
  clearTimeout(debounce);
});
filters?.q.addEventListener("input",e=>{ if (!e.isComposing && !composing) scheduleSearch(); });
filters?.q.addEventListener("compositionend",()=>{composing=false;scheduleSearch(60);});
filters?.q.addEventListener("search",()=>{if (searchDirty) scheduleSearch(0);});
filters?.group.addEventListener("change",changeFilters);
scroller?.addEventListener("scroll",()=>{
 if (scrollFrame) return;
 scrollFrame=requestAnimationFrame(()=>{
 scrollFrame=0;
  glintRect = null;
  updateScrollMask();
  const r=$(".range");if(!r)return;
  if (previewID && !markup && (previewKind === "hover" || !visibleRow(activeRow))) closePreview();
  else clearTimeout(hoverTimer);
  if (panelHidden || searchDirty || restoring || pendingIndex !== null) return;
  const first=Math.floor(scroller.scrollTop/rangeHeight),offset=Number(r.dataset.offset),count=r.querySelectorAll(".record").length;
  if ((first<offset+2 && offset>0)||(first+Math.ceil(scroller.clientHeight/rangeHeight)>offset+count-3 && offset+count<Number(r.dataset.total))) {
    const next=Math.max(0,first-6);if(next!==Number(filters.offset.value)){filters.offset.value=next;preserveSelection=true;refresh();}
  }
 });
},{passive:true});
function activeID(el) { return el?.closest("[data-id]")?.dataset.id || $(".menu")?.dataset.id || selected; }
function confirmAction(message) {
  clearGlint();clearTimeout(hoverTimer);
  const box=$("#confirm");box.querySelector("p").textContent=message;
  return new Promise(resolve=>{box.addEventListener("close",()=>resolve(box.returnValue==="ok"),{once:true});box.returnValue="cancel";box.showModal();});
}
function resetVisionTest(message) {
  const status = $("#vision-status");
  if (!status) return;
  status.textContent = message;
  delete status.dataset.testing;
  $("#vision-form [data-action=visionTest]").disabled = false;
}
function setEditor(detail,open) {
  const editor = detail.querySelector(".vision-editor");
  const input = editor.querySelector("textarea");
  const text = detail.querySelector(".vision-text");
  if (open) {
    stopLoupe();
    previewRequest?.abort();
    input.value = text.textContent;
    editor.querySelector("output").textContent = "";
  }
  editor.hidden = !open;
  text.hidden = open;
  detail.querySelector(":scope > .actions").hidden = open;
  if (open) input.focus();
}
$("#vision-form")?.addEventListener("input", () => {
  const status = $("#vision-status");
  if (status && (status.dataset.testing || status.textContent)) resetVisionTest("");
});
function sendVisionConfig(action, clear=false) {
  const form = $("#vision-form");
  if (!clear && !form.reportValidity()) return;
  const {password, enabled, ...patch} = Object.fromEntries(new FormData(form));
  patch.enabled = enabled === "on";
  const id = requestID();
  if (action === "visionTest") {
    const status = $("#vision-status");
    status.textContent = en ? "Testing with a sample image…" : "正在用内置样图测试…";
    status.dataset.testing = id;
    form.querySelector("[data-action=visionTest]").disabled = true;
  }
  send({action, password, patch, flag:clear,requestID:id});
}
// 首次明确请求图片工具时才加载，文本历史的启动、滚动不创建画布。
function loadImageTools() {
  return toolsReady ??= new Promise((resolve,reject)=>{
    const script = document.createElement("script");
    script.src = "/assets/markup.js";
    script.onload = resolve;
    script.onerror = () => { script.remove(); toolsReady = null; reject(new Error("markup.js")); };
    document.head.append(script);
  });
}
function stopLoupe() {
  loupe?.close();
  loupe = null;
}
async function imageAction(b,id,action) {
  if (markup || !panel || id !== previewID || id !== selected || !b.isConnected ||
      preview.querySelector("[data-preview-id]")?.dataset.previewId !== id) return;
  const image = b.closest(".image-controls").parentElement.querySelector(".preview-image");
  if (!image) return;
  keepPreview();
  previewKind = "manual";
  queuedEnter = null;
  previewRequest?.abort();
  if (action==="previousImage" || action==="nextImage") {
    stopLoupe();
    const images = [...preview.querySelectorAll(".preview-image")];
    const offset = action==="nextImage" ? 1 : -1;
    const target = images[(images.indexOf(image)+images.length+offset)%images.length];
    target.parentElement.querySelector('[data-action="'+action+'"]')?.focus({preventScroll:true});
    target.scrollIntoView({block:"start",behavior:reducedMotion.matches?"instant":"smooth"});
    return;
  }
  try { await loadImageTools(); }
  catch { if (b.isConnected) toast(en?"Image tools unavailable":"暂时无法加载图片工具"); return; }
  if (markup || !b.isConnected || !image.isConnected || id!==previewID || id!==selected || !currentResults()) return;
  if (action==="loupe") {
    loupe = ImageLoupe.cycle(loupe,b,image,preview);
    return;
  }
  stopLoupe();
  markup = new MarkupEditor($("#markup"),image,id,b.dataset.source,() => { markup = null; });
  markup.open(action === "crop");
}
async function act(b) {
  const token = openID;
  if (menu && (menu.inert || !menu.contains(b) || activeID(b) !== menuID)) return;
  let action=b.dataset.action;const id=activeID(b);
  if (panel && b.closest("#preview") && !currentResults()) return;
  if (b.closest(".record") && (!currentResults() || b.closest(".record") !== activeRow || !visibleRow(activeRow))) return;
  if (action==="clearSearch") {
    filters.q.value = "";
    queuedEnter = null;
    clearTimeout(debounce);
    updateTooltips();
    filters.q.focus();
    refresh(true);
    return;
  }
  if (action==="clearGroup" || action==="clearFilters" || action==="clearCategory") {
    if (action !== "clearCategory") filters.group.value = "";
    if (action !== "clearGroup") filters.tab.value = category = "all";
    if (action === "clearFilters") filters.q.value = "";
    filters.q.focus();
    changeFilters();
    return;
  }
  if (action==="toggleFavorites") {
    filters.tab.value = filters.tab.value === "favorite" ? category : "favorite";
    changeFilters();
    return;
  }
  if (["markup","crop","loupe","nextImage","previousImage"].includes(action)) return imageAction(b,id,action);
  const mode = b.dataset.mode || $(".menu")?.dataset.tab || currentTab;
  if(b.dataset.confirm && !(await confirmAction(b.dataset.confirm)))return;
  if (menu && (token !== openID || menu.inert || id !== menuID || !b.isConnected)) return;
  if (action==="visionDefault") {
    const prompt = $("#vision-form textarea");
    prompt.value = prompt.dataset.default;
    return;
  }
  if (action==="visionTest") {sendVisionConfig(action);return;}
  if (action==="visionClear") {sendVisionConfig("visionSave",true);return;}
  const detail = b.closest(".vision-detail");
  const index = Number(b.dataset.visionIndex ?? detail?.dataset.visionIndex ?? 0);
  if (action==="visionManage") {openPreview(id,"manual",b.matches(".vision-chip") ? index : undefined);return;}
  if (detail) {
    if (panelHidden || !panel || id!==previewID || id!==selected || searchDirty) return;
    keepPreview();
    previewKind="manual";
    const editor = detail.querySelector(".vision-editor");
    if (action==="visionEditOpen" || action==="visionEditCancel") {
      setEditor(detail, action==="visionEditOpen");
      return;
    }
    if (action==="visionEdit") {
      const input = editor.querySelector("textarea");
      const value = input.value.trim();
      if (!value || new TextEncoder().encode(value).length > 65536 || value.includes("\0")) {
        editor.querySelector("output").textContent = en ? "Enter a description of up to 64 KiB." : "请输入不超过 64 KiB 的有效描述。";
        input.focus();
        return;
      }
      editor.dataset.request = requestID();
      input.readOnly = true;
      editor.querySelectorAll("button").forEach(b => b.disabled = true);
      send({action,id,index,value,requestID:editor.dataset.request});
      return;
    }
  }
  if (action.startsWith("vision")) {
    send({action,id,index});
    return;
  }
  if(action==="editNote"&&!$("#note")){send({action:"window",window:panel.dataset.menu,id,mode:currentTab});return;}
  if(action==="editNote") {$("#note").hidden=false;$('[data-action="note"]').hidden=false;$("#note").focus();return;}
  if(action==="preview" && panel){openPreview(id);return;}
  if(action==="menu"){send({action:"window",window:panel.dataset.menu,id,mode:currentTab});return;}
  const message = {action,id,index,window:b.dataset.window,plain:b.dataset.plain==="true",confirmed:!!b.dataset.confirm,
        field:b.dataset.field,mode,value:action==="note"?$("#note").value:b.dataset.value};
  if (action==="copy" && panel) {
    clearCopyFeedback();
    message.requestID = requestID();
    copyFeedback = {token:message.requestID,id,plain:message.plain,description:mode==="description",index};
  }
  send(message);
}
document.addEventListener("click", e=>{
  if(e.target.closest("#confirm"))return;
  const b=e.target.closest("[data-action]");if(b){e.preventDefault();act(b);return;}
  const row=e.target.closest(".record");
  if (!row || !currentResults()) return;
  pick(row.dataset.id);
  if (panel.dataset.click.startsWith("singleClick") && visibleRow(row)) send({action:panel.dataset.click.endsWith("Paste")?"paste":"copy",id:selected});
});
document.addEventListener("dblclick",e=>{
  if(e.target.closest("#preview") && !e.target.closest("button,select,a,input,textarea")) {
    if (loupe) return;
    const id = preview.querySelector("[data-preview-id]")?.dataset.previewId;
    if (id && id === previewID && id === selected) { e.preventDefault(); executeKey("Enter"); }
    return;
  }
  if(!panel || !currentResults() || e.target.closest("button") || !visibleRow(e.target.closest(".record")) || !panel.dataset.click.startsWith("doubleClick"))return;
  send({action:panel.dataset.click.endsWith("Paste")?"paste":"copy",id:activeID(e.target)});
});
document.addEventListener("auxclick",e=>{
  const row=e.target.closest(".record");
  if (e.button!==1 || !row || e.target.closest("button") || !currentResults() || !visibleRow(row)) return;
  pick(row.dataset.id);
  const mode=panel.dataset.middle;
  if (mode!=="disabled") send({action:mode.includes("Paste")?"paste":"copy",id:selected,plain:mode.endsWith("Plain")});
});
document.addEventListener("contextmenu",e=>{if(e.target.closest(".record")){e.preventDefault();if(!currentResults())return;pick(activeID(e.target));send({action:"window",window:panel.dataset.menu,id:selected,mode:currentTab});}});
document.addEventListener("dragstart",e=>{if(e.target.closest(".record")){e.preventDefault();if(!currentResults())return;clearTimeout(hoverTimer);send({action:"drag",id:activeID(e.target)});}});
// 原文件可能已移动或无法解码，移除失效图片后保留文件名、图标和路径。
document.addEventListener("error", e => {
  const img = e.target;
  if (panelHidden && img.matches?.("#history img")) historyDirty = true;
  if (!img.matches?.('.record[data-kind="files"] .record-image, .file-thumbnail, .file-preview .preview-image')) return;
  const hovered = previewKind === "hover" && preview.contains(img);
  if (img.matches(".record-image")) img.closest(".record")?.querySelector(".vision-button:not(.described)")?.remove();
  if (img.matches(".file-thumbnail")) img.closest(".file-chip")?.querySelector(".vision-chip:not(.described)")?.remove();
  if (img.matches(".preview-image")) {
    if (loupe?.image === img) stopLoupe();
    const detail = img.parentElement.querySelector(".image-controls");
    if (detail?.querySelector(".vision-text")) {
      const offline = detail.querySelector(".vision-offline");
      if (offline) offline.hidden = false;
      detail.querySelectorAll(".picture-tool,.markup-open").forEach(b=>b.remove());
      detail.querySelector("[data-action=visionStart]")?.remove();
    } else detail?.remove();
  }
  (img.closest(".image-row") || img).remove();
  if (hovered && !preview.querySelector(".preview-image,.vision-text")) closePreview();
}, true);
document.addEventListener("pointerover",e=>{
  if (!panel || e.pointerType !== "mouse" || previewKind === "manual" || e.buttons || $("#confirm").open) return;
  if (e.target.closest(".record-actions,.vision-chip")) { clearTimeout(hoverTimer); return; }
  const row = e.target.closest(".record");
  if (!row || (row.contains(e.relatedTarget) && !e.relatedTarget?.closest?.(".record-actions"))) return;
  clearTimeout(hoverTimer);
  if (row.dataset.id === previewID) { keepPreview(); return; }
  const thumbnail = row.querySelector(".record-image, .file-thumbnail");
  if (panel.dataset.hoverImage === "true" && thumbnail) {
    hoverTimer = setTimeout(() => {
      if (row.isConnected && row.matches(":hover") && !row.querySelector(".record-actions:hover") &&
          thumbnail.isConnected && !previewID && !$("#confirm").open && selected===row.dataset.id) openPreview(selected,"hover");
    }, Number(panel.dataset.delay.slice(2)));
  }
});
document.addEventListener("pointerout", e => {
  const row = e.target.closest(".record");
  if (row && !row.contains(e.relatedTarget)) {
    clearTimeout(hoverTimer);
    if (row.dataset.id === previewID) scheduleDismiss();
  }
});
if (panel) {
  preview.addEventListener("pointerenter", () => { clearTimeout(hoverTimer); keepPreview(); });
  preview.addEventListener("pointerleave", () => { if (previewKind === "hover") closePreview(); });
  panel.addEventListener("pointermove", e => {
    if (!previewID) return;
    if (preview.contains(e.target) || e.target.closest(".record")?.dataset.id === previewID) keepPreview();
    else scheduleDismiss();
  });
  panel.addEventListener("pointerleave", () => { clearTimeout(hoverTimer); scheduleDismiss(); });
}
function focusRecord(row) {
  if (document.activeElement === filters.q) {
    $("#selection-status").textContent = row.querySelector(".record-body").innerText.trim().slice(0, 100);
  } else {
    row.focus({preventScroll:true});
  }
  const r = row.getBoundingClientRect(), view = scroller.getBoundingClientRect();
  if (r.top < view.top+6 || r.height > view.height-12) scroller.scrollTop += r.top-view.top-6;
  else if (r.bottom > view.bottom-6) scroller.scrollTop += r.bottom-view.bottom+6;
  updateScrollMask();
}
// 离屏选择保留 ID 和原绝对位置。第一次按键只找回记录，不能补发旧动作。
function executeKey(key) {
  if (!selected || !currentResults() || restoring || $("#confirm").open) return true;
  if (key === " " && panel.dataset.space !== "true") return false;
  if (!visibleRow(activeRow)) {
    queuedEnter = null;
    if (activeRow?.isConnected && !historyRequest) focusRecord(activeRow);
    else {
      // 即使旧行仍在 DOM，迟到的滚动分页也会把它换掉。用定位请求取代这次分页。
      restoring = true;
      preserveSelection = false;
      filters.offset.value = String(Math.max(0,selectedIndex-6));
      refresh();
    }
    toast(en ? "Selection was off screen. Check the record and press again." : "已定位选中记录，请确认后再按一次。");
    return true;
  }
  const id = selected, mode = currentTab;
  if (key===" ") {
    if (previewID===id) closePreview(); else openPreview(id);
    return true;
  }
  if (previewID && (previewID !== id || preview.hidden || preview.querySelector("[data-preview-id]")?.dataset.previewId !== id)) return true;
  if (key==="Enter") {
    $("#notice").replaceChildren();
    send({action:"paste",id});
    return true;
  }
  if (key==="Delete" || key==="Backspace") {
    if (activeRow.dataset.delete !== "true") {toast(en?"Protected record":"该记录受保护");return true;}
    const message = activeRow.dataset.confirmDelete;
    const remove = () => send({action:"delete",id,confirmed:!!message,mode});
    if (message) confirmAction(message).then(ok => {if (ok && !panelHidden) remove();});
    else remove();
    return true;
  }
  return false;
}
function navigate(key){
  if (markup) { markup.key(key); return true; }
  if ($("#confirm").open || panelHidden || composing) return false;
  if (loupe && key==="Escape") { stopLoupe(); return true; }
  if (loupe?.key(key)) return true;
  if(key==="Escape"){if(previewID)closePreview();else send({action:"close"});return true;}
  if(!panel)return false;
  if (key === "focusSearch") { focusSearch(); return true; }
  if(key==="ArrowDown"||key==="ArrowUp"){
    queuedEnter = null;
    lockPointer();
    if (searchDirty || restoring) return true;
    const step=key==="ArrowDown"?1:-1;
    // 常规导航直接沿当前行移动，不重复遍历分页或在聚焦前强制计算渐隐。
    const adjacent = activeRow?.isConnected && (step>0 ? activeRow.nextElementSibling : activeRow.previousElementSibling);
    if (adjacent && adjacent.classList.contains("record")) {
      pick(adjacent.dataset.id,adjacent,false);
      focusRecord(adjacent);
      return true;
    }
    const rows=[...scroller.querySelectorAll(".record")],idx=rows.findIndex(e=>e.dataset.id===selected);
    if (idx < 0 && selected) {
      const visible = rows.filter(visibleRow);
      const row = step > 0 ? visible[0] : visible.at(-1);
      if (row) {pick(row.dataset.id);focusRecord(row);}
      return true;
    }
    const n=idx+step;
    if(rows[n]){
      pick(rows[n].dataset.id);
      focusRecord(rows[n]);
    }
    else if(rows.length){
      const r=$(".range"),off=Number(r.dataset.offset),total=Number(r.dataset.total);
      if(step>0&&off+rows.length<total||step<0&&off>0){
        pendingIndex = step > 0 ? off + rows.length : off - 1;
        filters.offset.value = step > 0 ? pendingIndex : Math.max(0, off - 30);
        refresh();
      }
    }return true;
  }
  if (!["Enter"," ","Delete","Backspace"].includes(key)) return false;
  if (restoring) return true;
  if (key==="Enter" && (searchDirty || historyRequest)) {
    if (searchDirty) refresh(true);
    else if (preserveSelection && !visibleRow(activeRow)) return executeKey(key);
    expectedSelection = "";
    queuedEnter = historyRequest;
    return true;
  }
  if (historyRequest || searchDirty) return true;
  return executeKey(key);
}
const editing=el=>!!el?.closest?.("input:not([type=hidden]),textarea,select,[contenteditable],dialog");
document.addEventListener("pointerdown",e=>{
  if (e.button===0 && e.target.closest(".search-field") && !e.target.closest("button,input")) {
    e.preventDefault(); filters.q.focus(); return;
  }
  if(e.button===0 && e.target.closest(".toolbar,.dialog-page header") && !e.target.closest("button,input,select,a,label,textarea,.search-field")){
    e.preventDefault(); send({action:"dragPanel"});
  }
  if(editing(e.target))send({action:"editBegin"});
});
document.addEventListener("focusin",e=>{if(editing(e.target))send({action:"editBegin"});});
document.addEventListener("focusout",e=>{if(!markup&&editing(e.target)&&!editing(e.relatedTarget))send({action:"editEnd"});});
document.addEventListener("keydown",e=>{
 if (markup) return;
 if(panel && !e.isComposing && !$("#confirm").open && ((e.metaKey||e.ctrlKey)&&e.key.toLowerCase()==="f" || e.key==="/"&&!editing(e.target))){e.preventDefault();filters.q.focus();return;}
 if(e.isComposing||e.keyCode===229||$("#confirm").open||e.metaKey||e.ctrlKey||e.altKey)return;
  if(e.target.closest("button,a") && ["Enter"," "].includes(e.key))return;
  if(editing(e.target)&&!(e.target===filters?.q&&["ArrowDown","ArrowUp","Escape","Enter"].includes(e.key)))return;if(e.repeat&&["Enter"," ","Delete","Backspace"].includes(e.key)){e.preventDefault();return;}if(navigate(e.key))e.preventDefault();});
function syncDisplaySettings() {
  const density = $("#density");
  if (!density) return;
  const lines = $('[data-setting="clipboard.display.textMaxLines"]');
  density.value = ["2","3","4"].includes(lines.value) ? lines.value : "custom";
  lines.closest("label").hidden = density.value !== "custom";
  $("#range-hint").hidden = $('[data-setting="clipboard.window.selectRangeOnOpen"]').value !== "favorite";
}
syncDisplaySettings();
function showTint(input) {
  const percent = input.value + "%";
  input.parentElement.nextElementSibling.textContent = percent;
  input.setAttribute("aria-valuetext", percent);
}
function syncGlassControls() {
  const style = $('#glass-settings input[type="radio"]:checked')?.value;
  for (const input of document.querySelectorAll("[data-glass-tint]")) {
    input.closest(".glass-tint").hidden = input.dataset.glassTint !== style;
    showTint(input);
  }
}
syncGlassControls();
for (const input of document.querySelectorAll("[data-glass-tint]")) {
  const base = Number(input.dataset.default);
  const track = input.parentElement;
  track.style.setProperty("--default-tick", "calc("+base+"% + "+(7.5-.15*base)+"px)");
  // 仅在拖动时吸附。键盘和辅助技术仍可按 1% 微调。
  let dragging = false;
  input.addEventListener("pointerdown", () => { dragging = true; });
  for (const event of ["pointerup","pointercancel","lostpointercapture","blur","keydown"]) {
    input.addEventListener(event, () => { dragging = false; });
  }
  input.addEventListener("input", () => {
    if (dragging && Math.abs(input.valueAsNumber-base) <= 2) input.valueAsNumber = base;
    if (input.getAttribute("aria-valuetext") === input.value+"%") return;
    showTint(input);
    send({action:"previewGlassTint", mode:input.dataset.glassTint, value:input.value});
  });
  input.closest(".glass-tint").querySelector(".tint-default").addEventListener("click", () => {
    if (input.valueAsNumber === base) return;
    input.valueAsNumber = base;
    showTint(input);
    sendSetting(input.dataset.setting, base);
  });
}
function sendSetting(path, value) {
  const patch = {}; let at = patch; const keys = path.split(".");
  keys.slice(0, -1).forEach(k => { at[k] = {}; at = at[k]; });
  at[keys.at(-1)] = value;
  send({action: "settings", patch});
}
document.addEventListener("change",e=>{
  const el=e.target;
  if (el.id === "density") {
    const lines = $('[data-setting="clipboard.display.textMaxLines"]');
    lines.closest("label").hidden = el.value !== "custom";
    if (el.value === "custom") {lines.focus();lines.select();return;}
    lines.value = el.value;
    sendSetting(lines.dataset.setting,Number(el.value));
    return;
  }
  if(!el.dataset.setting || !el.reportValidity())return;
  if (el.dataset.setting === "shortcuts.winV") {
    send({action:"saveShortcut",field:el.dataset.setting,value:el.checked?"Win+V":""});
    el.checked = !el.checked;
    return;
  }
  if (el.dataset.setting === "appearance.glassStyle") syncGlassControls();
  let value=el.type==="checkbox"?el.checked:el.type==="number"||el.type==="range"?Number(el.value):el.value;
  if(el.dataset.list)value=el.value.split(/\r?\n/).map(s=>s.trim()).filter(Boolean);
  if (/^clipboard\.content\.itemAction(s|Order)$/.test(el.dataset.setting)) {
    value=value.filter(a=>a!=="star");
    el.value=value.join("\n");
  }
  sendSetting(el.dataset.setting, value);
});
document.addEventListener("submit",async e=>{
  const form=e.target;
  if (form.id==="vision-form") {e.preventDefault();sendVisionConfig("visionSave");return;}
  if(!form.dataset.command)return;e.preventDefault();
  const values=Object.fromEntries(new FormData(form));
  if (form.dataset.command === "export") {
    const file = values.path.split(/[\\/]/).at(-1);
    if (!file.trim() || (file.includes(".") && !/\.vitropastebak$/i.test(file))) {
      toast(en ? "Choose a .vitropastebak file" : "请选择 .vitropastebak 备份文件");form.elements.path.focus();return;
    }
    if (values.password && Array.from(values.password).length < 8) {
      toast(en ? "Use at least 8 characters for the password" : "备份密码至少需要 8 个字符");form.elements.password.focus();return;
    }
  }
  if (form.dataset.command==="import" && values.mode==="overwrite" &&
      !await confirmAction(en ? "Replace current history and settings with this backup?" : "确认用备份覆盖当前历史和设置？")) return;
  if (form.dataset.command==="move" &&
      !await confirmAction(en ? "Move history and settings to the selected folder?" : "确认将历史和设置迁移到所选目录？")) return;
  send({...values,action:form.dataset.command,id:form.dataset.id,flag:values.flag==="on",confirmed:true});
  if(form.password)form.password.value="";
});
const floating = !panel && (preview || $("#menu"));
function syncGeometry() {
  if (menu?.inert) return;
  const bounds = (floating.querySelector(".menu") || floating).getBoundingClientRect();
  send({action:"geometry", rect:{x:bounds.x,y:bounds.y,width:bounds.width,height:bounds.height}});
}
if(floating) new ResizeObserver(syncGeometry).observe(floating);
// 由浏览器解析 CSS 色彩空间，多色渐变没有单一等价值。
function colorEquivalents(value) {
  if (!CSS.supports("color", value) || /(?:var|env|attr)\(|currentcolor/i.test(value)) return "";
  const canvas = document.createElement("canvas");
  canvas.width = canvas.height = 1;
  const ctx = canvas.getContext("2d", {willReadFrequently:true});
  if (!ctx) return "";
  ctx.fillStyle = value;
  let channels, alpha = 1;
  const normalized = ctx.fillStyle;
  if (/^#[\da-f]{6}$/i.test(normalized)) {
    channels = normalized.slice(1).match(/../g).map(n => parseInt(n, 16));
  } else if (/^rgba?\([\d., ]+\)$/.test(normalized)) {
    channels = normalized.match(/[\d.]+/g).map(Number);
    alpha = channels[3] ?? 1;
  } else {
    ctx.fillRect(0, 0, 1, 1);
    channels = ctx.getImageData(0, 0, 1, 1).data;
    alpha = channels[3] / 255;
  }
  const [r, g, b] = channels;
  const max = Math.max(r, g, b), min = Math.min(r, g, b), chroma = max - min;
  const light = (min + max) / 510;
  let hue = 0;
  if (chroma) {
    if (max === r) hue = (g - b) / chroma;
    else if (max === g) hue = (b - r) / chroma + 2;
    else hue = (r - g) / chroma + 4;
  }
  const sat = chroma ? chroma / (255 * (1 - Math.abs(2 * light - 1))) : 0;
  const opacity = alpha === 1 ? "" : ` / ${+alpha.toFixed(3)}`;
  const rgb = `rgb(${r} ${g} ${b}${opacity})`;
  const hsl = `hsl(${Math.round((hue * 60 + 360) % 360) % 360} ${Math.round(sat * 100)}% ${Math.round(light * 100)}%${opacity})`;
  const bytes = alpha === 1 ? [r, g, b] : [r, g, b, Math.round(alpha * 255)];
  const hex = "#" + bytes.map(n => n.toString(16).padStart(2, "0")).join("").toUpperCase();
  if (/^rgb/i.test(value)) return hex + " · " + hsl;
  if (/^hsl/i.test(value)) return hex + " · " + rgb;
  return rgb + " · " + hsl;
}
function decorate(){
  document.querySelectorAll("[data-color]").forEach(el => {
    const value = el.dataset.color;
    el.style.setProperty("--swatch", value);
    const output = el.parentElement.querySelector(".color-equivalents");
    if (output && !output.textContent) output.textContent = colorEquivalents(value);
  });
}
const reducedMotion = matchMedia("(prefers-reduced-motion: reduce)");
let glintFrame = 0, glintTarget, glintRect = null, pointerX = 0, pointerY = 0;
let lastPointerX = null, lastPointerY = null, pointerLocked = false, pointerLockX = null, pointerLockY = null;
function lockPointer(reopened = false) {
  if (reopened) lastPointerX = lastPointerY = null;
  pointerLocked = true;
  pointerLockX = lastPointerX;
  pointerLockY = lastPointerY;
  clearGlint();
}
document.addEventListener("pointermove", event => {
  if (event.pointerType !== "mouse") return;
  lastPointerX = event.clientX;
  lastPointerY = event.clientY;
}, {passive: true});
function clearGlint() {
  cancelAnimationFrame(glintFrame);
  glintFrame = 0;
  glintTarget?.classList.remove("reflecting");
  glintTarget = null;
  glintRect = null;
}
scroller?.addEventListener("pointermove", event => {
  if (event.pointerType !== "mouse" || event.buttons || $("#confirm").open || !currentResults()) return;
  if (pointerLocked) {
    if (pointerLockX === null) {
      pointerLockX = event.clientX;
      pointerLockY = event.clientY;
      return;
    }
    if (Math.hypot(event.clientX - pointerLockX, event.clientY - pointerLockY) < 4) return;
    pointerLocked = false;
  }
  const card = event.target.closest(".record");
  if (previewKind === "manual" && card !== activeRow) {clearGlint();return;}
  if (card && card.dataset.id !== selected) {
    queuedEnter = null; restoring = false;
    const focusedRow = document.activeElement.closest(".record");
    pendingIndex = null;
    pick(card.dataset.id,card);
    if (focusedRow && focusedRow !== card) scroller.focus({preventScroll:true});
  }
  if (card !== glintTarget) clearGlint();
  if (!card || reducedMotion.matches) return;
  glintTarget = card;
  pointerX = event.clientX;
  pointerY = event.clientY;
  if (!glintFrame) glintFrame = requestAnimationFrame(() => {
    glintFrame = 0;
    if (!card.isConnected || card !== activeRow) return;
    const r = glintRect || (glintRect = card.getBoundingClientRect());
    const y = Math.min(1,Math.max(0,(pointerY-r.top)/r.height));
    const light = card.querySelector(".record-glint").style;
    light.setProperty("--mx",Math.max(0,Math.min(r.width,pointerX-r.left))+"px");
    light.setProperty("--glint-scale",String(.72+.28*y));
    light.setProperty("--glint-opacity",String(1-.7*y));
    card.classList.add("reflecting");
  });
});
scroller?.addEventListener("pointerleave", clearGlint);
document.addEventListener("pointerdown",e=>{
  clearGlint();
  clearTimeout(hoverTimer);
  // 点击列表先收起旧预览，随后仍按用户的单击、双击偏好处理该行。
  if (e.button===0 && previewID && !markup && scroller.contains(e.target)) closePreview();
},true);
reducedMotion.addEventListener("change", clearGlint);
let revealRequest, concealedBody;
function endReveal(){
  revealRequest?.abort(); revealRequest=null;
  if(concealedBody){concealedBody.node.replaceChildren(...concealedBody.children);concealedBody=null;}
}
async function reveal(button){
  endReveal();
  const controller = new AbortController();
  revealRequest=controller;
  const body=$("#preview .rich");
  if (!body) return;
  try {
    const doc=await readDocument("/fragments/preview?reveal=1&id="+encodeURIComponent(button.dataset.id),controller.signal);
    if(controller.signal.aborted || !button.isConnected)return;
    const content=doc.querySelector(".rich") || doc.querySelector(".preview-image");
    if(!content)return;
    concealedBody={node:body,children:[...body.childNodes]};
    body.replaceChildren(content);
  } catch(err) {if(!controller.signal.aborted)toast(en?"Preview unavailable":"暂时无法预览");}
}
document.addEventListener("pointerdown",e=>{
  if(e.button===0 && e.target.id==="reveal"){e.target.setPointerCapture(e.pointerId);reveal(e.target);}
});
for(const event of ["pointerup","pointercancel","lostpointercapture"])document.addEventListener(event,endReveal);
document.addEventListener("focusout",e=>{ if(e.target.id==="reveal") endReveal(); });
window.addEventListener("blur",endReveal);
document.addEventListener("keydown",e=>{if(e.target.id==="reveal" && [" ","Enter"].includes(e.key)){e.preventDefault();if(!e.repeat)reveal(e.target);}});
document.addEventListener("keyup",e=>{if(e.target.id==="reveal")endReveal();});

/* 双端统一的快捷键录制器（macOS 键帽符号 / Windows 键帽文字，使用 e.code 避开 Option 死键与输入法干扰） */
const isMac = root.dataset.platform === "darwin";
let activeRecorder = null;
let shortcutStatus = {};
function renderShortcutStatus() {
  for (const rec of document.querySelectorAll(".shortcut-recorder")) {
    const state = shortcutStatus[rec.dataset.setting];
    if (!state || rec === activeRecorder) continue;
    renderShortcut(rec, state.value);
    rec.closest(".shortcut-field").querySelector(".shortcut-error").textContent = state.error || "";
    const summary = document.querySelector('[data-shortcut-summary="'+rec.dataset.setting+'"]');
    if (summary) {
      summary.dataset.rawValue=state.value;
      syncShortcutSummaries(null);
    }
  }
  const winV = $('[data-setting="shortcuts.winV"]'), status = shortcutStatus["shortcuts.winV"];
  if (winV && status) {
    winV.checked = !!status.value;
    $("#winv-error").textContent = status.error || "";
  }
}
function parseShortcutParts(raw) {
  const state = {ctrl: false, alt: false, shift: false, superKey: false, key: ""};
  for (const part of String(raw || "").split("+")) {
    const token = part.trim().toUpperCase();
    if (!token) continue;
    if (token === "CTRL" || token === "CONTROL") state.ctrl = true;
    else if (token === "ALT" || token === "OPTION") state.alt = true;
    else if (token === "SHIFT") state.shift = true;
    else if (["WIN", "SUPER", "COMMAND", "CMD", "META"].includes(token)) state.superKey = true;
    else state.key = token === "SPACE" ? "Space" : token;
  }
  return state;
}
function formatShortcutCanonical(state) {
  if (!state.key) return "";
  const parts = [];
  if (state.ctrl) parts.push("Ctrl");
  if (state.alt) parts.push("Alt");
  if (state.shift) parts.push("Shift");
  if (state.superKey) parts.push(isMac ? "Cmd" : "Win");
  parts.push(state.key);
  return parts.join("+");
}
function shortcutIdentity(raw) {
  const s = parseShortcutParts(raw);
  if (!s.key) return "";
  return [s.ctrl ? "ctrl" : "", s.alt ? "alt" : "", s.shift ? "shift" : "", s.superKey ? "super" : "", s.key.toLowerCase()].filter(Boolean).join("+");
}
function shortcutTokens(state) {
  const list = [];
  if (isMac) {
    if (state.ctrl) list.push("⌃");
    if (state.alt) list.push("⌥");
    if (state.shift) list.push("⇧");
    if (state.superKey) list.push("⌘");
  } else {
    if (state.ctrl) list.push("Ctrl");
    if (state.alt) list.push("Alt");
    if (state.shift) list.push("Shift");
    if (state.superKey) list.push("Win");
  }
  if (state.key) list.push(state.key);
  return list;
}
function setKeycaps(box, tokens, placeholder = "") {
  box.replaceChildren();
  if (!tokens.length) {
    const span = document.createElement("span");
    span.className = "shortcut-placeholder";
    span.textContent = placeholder;
    box.append(span);
    return;
  }
  tokens.forEach((token, idx) => {
    if (!isMac && idx > 0) {
      const plus = document.createElement("span");
      plus.className = "shortcut-plus";
      plus.textContent = "+";
      box.append(plus);
    }
    const kbd = document.createElement("kbd");
    kbd.textContent = token;
    box.append(kbd);
  });
}
function renderShortcut(rec, value) {
  rec.dataset.value = value;
  const box = rec.querySelector(".shortcut-keys");
  const clear = rec.querySelector(".shortcut-clear");
  if (clear) clear.hidden = !value;
  if (!box) return;
  const parsed = parseShortcutParts(value);
  setKeycaps(box, parsed.key ? shortcutTokens(parsed) : [], rec.dataset.empty || (en ? "Not set" : "未设置"));
}
function syncShortcutSummaries(payload) {
  document.querySelectorAll("[data-shortcut-summary]").forEach(el => {
    const raw = payload
      ? el.dataset.shortcutSummary.split(".").reduce((obj, k) => obj?.[k], payload)
      : el.dataset.rawValue ?? el.textContent.trim();
    el.dataset.rawValue = String(raw || "");
    const parsed = parseShortcutParts(raw);
    const tokens = parsed.key ? shortcutTokens(parsed) : [];
    el.textContent = tokens.length ? tokens.join(isMac ? " " : " + ") : (en ? "Not set" : "未设置");
  });
}
function initShortcutRecorders() {
  document.querySelectorAll(".shortcut-recorder").forEach(rec => renderShortcut(rec, rec.dataset.value || ""));
  syncShortcutSummaries(null);
}
function renderLiveModifiers(rec, e) {
  const box = rec.querySelector(".shortcut-keys");
  if (!box) return;
  const tokens = shortcutTokens({ctrl: e.ctrlKey, alt: e.altKey, shift: e.shiftKey, superKey: e.metaKey, key: ""});
  if (!tokens.length) {
    setKeycaps(box, [], rec.dataset.prompt || (en ? "Press shortcut…" : "请按下快捷键…"));
    return;
  }
  setKeycaps(box, tokens);
  const ellipsis = document.createElement("span");
  ellipsis.className = "shortcut-placeholder";
  ellipsis.textContent = "…";
  box.append(ellipsis);
}
function startRecording(rec) {
  if (activeRecorder === rec) return;
  if (activeRecorder) stopRecording(true, false);
  activeRecorder = rec;
  rec.dataset.recording = "true";
  const box = rec.querySelector(".shortcut-keys");
  if (box) setKeycaps(box, [], rec.dataset.prompt || (en ? "Press shortcut…" : "请按下快捷键…"));
  rec.querySelector(".shortcut-capture")?.focus();
  send({action: "shortcutRecord", flag: true});
}
function stopRecording(restore = true, notifyNative = true) {
  if (!activeRecorder) return;
  const rec = activeRecorder;
  activeRecorder = null;
  delete rec.dataset.recording;
  if (restore) renderShortcut(rec, rec.dataset.value || "");
  if (notifyNative) send({action: "shortcutRecord", flag: false});
}
function eventShortcutKey(e) {
  const code = e.code || "";
  if (/^Key[A-Z]$/.test(code)) return code.slice(3);
  if (/^Digit[0-9]$/.test(code)) return code.slice(5);
  if (code === "Space") return "Space";
  if (/^F([1-9]|1[0-2])$/.test(code)) return code;
  return "";
}
function isModifierEvent(e) {
  return ["Shift", "Control", "Alt", "Meta", "OS"].includes(e.key) || /^(Shift|Control|Alt|Meta|OS)(Left|Right)$/.test(e.code || "");
}
function commitShortcut(rec, value) {
  const targetId = shortcutIdentity(value);
  if (targetId) {
    const duplicate = [...document.querySelectorAll(".shortcut-recorder")].some(
      other => other !== rec && shortcutIdentity(other.dataset.value) === targetId
    );
    if (duplicate) {
      rec.closest(".shortcut-field").querySelector(".shortcut-error").textContent = en ? "This shortcut is already in use" : "该快捷键与另一项重复";
      return;
    }
  }
  stopRecording(true, false);
  send({action:"saveShortcut",field:rec.dataset.setting,value});
}
document.addEventListener("click", e => {
  const clear = e.target.closest(".shortcut-clear");
  if (clear) {
    e.preventDefault();
    const rec = clear.closest(".shortcut-recorder");
    if (rec) commitShortcut(rec, "");
    return;
  }
  const cap = e.target.closest(".shortcut-capture");
  if (cap) {
    e.preventDefault();
    const rec = cap.closest(".shortcut-recorder");
    if (rec) {
      if (activeRecorder === rec) stopRecording(true, true);
      else startRecording(rec);
    }
    return;
  }
  if (activeRecorder && !activeRecorder.contains(e.target)) stopRecording(true, true);
}, true);
document.addEventListener("keydown", e => {
  if (!activeRecorder) return;
  e.preventDefault();
  e.stopPropagation();
  e.stopImmediatePropagation();
  if (e.repeat) return;
  const hasMod = e.ctrlKey || e.altKey || e.shiftKey || e.metaKey;
  if (!hasMod && e.key === "Escape") { stopRecording(true, true); return; }
  if (!hasMod && (e.key === "Backspace" || e.key === "Delete")) { commitShortcut(activeRecorder, ""); return; }
  if (isModifierEvent(e)) { renderLiveModifiers(activeRecorder, e); return; }
  const key = eventShortcutKey(e);
  if (!key) {
    toast(en ? "Supported keys: A–Z, 0–9, Space, F1–F12" : "仅支持 A–Z、0–9、空格或 F1–F12");
    return;
  }
  const isFn = /^F([1-9]|1[0-2])$/.test(key);
  if (!hasMod && !isFn) {
    toast(en ? "Include a modifier key (Cmd/Ctrl/Alt/Shift)" : isMac ? "请配合修饰键（如 ⌘、⌥、⌃、⇧）使用" : "请配合修饰键（如 Ctrl、Alt、Shift、Win）使用");
    return;
  }
  const canonical = formatShortcutCanonical({ctrl: e.ctrlKey, alt: e.altKey, shift: e.shiftKey, superKey: e.metaKey, key});
  commitShortcut(activeRecorder, canonical);
}, true);
document.addEventListener("keyup", e => {
  if (activeRecorder && isModifierEvent(e)) renderLiveModifiers(activeRecorder, e);
}, true);
window.addEventListener("blur", () => stopRecording(true, true));
document.addEventListener("visibilitychange", () => { if (document.hidden) stopRecording(true, true); });
window.addEventListener("pagehide", () => stopRecording(true, true));
initShortcutRecorders();
// defer 脚本在 HTMX 注册 load 请求之后再通知原生端，避免 visible 重复请求。
document.addEventListener("DOMContentLoaded", () => send({action:"ready"}), {once:true});
