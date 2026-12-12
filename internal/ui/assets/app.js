const root = document.documentElement;
const page = root.dataset.window;
let en = root.lang === "en-US";
const $ = s => document.querySelector(s);
const panel = $("#panel");
const filters = $("#filters");
const scroller = $("#scroll");
const preview = $("#preview");
let previewID = "", previewRequest, dismissTimer;
let searchDirty = false, historyRequest = null, queuedEnter = false, scrollFrame = 0;
let preserveSelection = false, restoreRecordFocus = false;
let selected = "", currentTab = "all", rangeHeight = 110, pendingIndex = null, hoverTimer, debounce, noticeTimer;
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
  if (window.chrome?.webview) window.chrome.webview.postMessage(message);
  else window.webkit?.messageHandlers.vitropaste.postMessage(JSON.stringify(message));
}
function toast(text) {
  clearTimeout(noticeTimer); $("#notice").textContent = text;
  noticeTimer = setTimeout(() => $("#notice").textContent = "", 5000);
}
function updateTooltips() {
  if (!panel) return;
  const pause = panel.querySelector('[data-action="pause"]');
  pause.title = pause.getAttribute("aria-pressed") === "true" ? pause.dataset.resume : pause.getAttribute("aria-label");
  const favorites = filters.querySelector('[data-action="toggleFavorites"]');
  favorites.setAttribute("aria-pressed", String(filters.tab.value === "favorite"));
  const group = filters.group;
  const clearGroup = filters.querySelector(".group-clear");
  const groupName = group.selectedOptions[0]?.textContent.trim() || "";
  clearGroup.hidden = !group.value;
  clearGroup.textContent = groupName + " ×";
  clearGroup.title = en ? "Clear group: " + groupName : "清除分组：" + groupName;
  clearGroup.setAttribute("aria-label", clearGroup.title);
  const clearSearch = filters.querySelector(".search-clear");
  if (clearSearch) clearSearch.hidden = !filters.q.value;
  group.title = [group.getAttribute("aria-label"), group.selectedOptions[0]?.textContent.trim()].filter(Boolean).join(" · ");
}
updateTooltips();
function closePreview(cancelHover = true) {
  if (cancelHover) clearTimeout(hoverTimer);
  clearTimeout(dismissTimer);
  dismissTimer = null;
  previewRequest?.abort();
  previewRequest = null;
  previewID = "";
  endReveal();
  if (panel) {
    preview.hidden = true;
    preview.replaceChildren();
  }
}
async function loadPreview(mode = "") {
  previewRequest?.abort();
  const controller = new AbortController();
  previewRequest = controller;
  try {
    const query = new URLSearchParams({id:previewID, mode});
    const doc = await readDocument("/fragments/preview?" + query, controller.signal);
    if (controller.signal.aborted) return;
    if (doc.querySelector("[data-preview-id]")?.dataset.previewId !== previewID) { closePreview(); return; }
    endReveal();
    preview.replaceChildren(...doc.body.childNodes);
    preview.hidden = false;
    decorate();
  } catch (err) {
    if (!controller.signal.aborted) { closePreview(); toast(en ? "Preview unavailable" : "暂时无法预览"); }
  }
}
function openPreview(id) {
  if (!panel || !id) return;
  closePreview();
  previewID = id;
  send({action:"selectPreview", id});
  loadPreview();
}
function scheduleDismiss() {
  if (previewID && !dismissTimer) dismissTimer = setTimeout(() => closePreview(false), 240);
}
function keepPreview() {
  clearTimeout(dismissTimer);
  dismissTimer = null;
}
function receive({name,payload}) {
  if (name === "liveBackdrop") root.dataset.liveBackdrop = String(payload === true);
  if (name === "appearance") theme(payload);
  if (name === "notice") toast(String(payload));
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
  if (name === "pluginsChanged" && $("#plugins")) htmx.ajax("GET","/fragments/plugins",{target:"#plugins",swap:"innerHTML"});
  if (name === "navigation") navigate(payload);
  if (name === "chosen") {
    if (payload.field === "pluginFolder" && page === "preference") {send({action:"pluginDirectory",path:payload.path});return;}
    const input=document.getElementById(payload.field);
    if (input) {input.value=payload.path;const group=input.closest("details");if (group) group.open=true;}
  }
  if (name === "release") {$("#release").textContent=payload.message;const b=$('[data-action="downloadUpdate"]');if(b)b.hidden=!payload.available;$('[data-action="installUpdate"]').hidden=!payload.path;$('[data-action="skipUpdate"]').hidden=!payload.available;}
  if (name === "paused" && panel) {
    const button = $('[data-action="pause"]');
    button.setAttribute("aria-pressed", String(payload));
    updateTooltips();
  }
  if (name === "openPreview") openPreview(payload);
  if (name === "hidden" && panel) { clearGlint(); closePreview(); if ($("#confirm").open) $("#confirm").close("cancel"); }
  if (name === "visible" && preview) endReveal();
  if (name === "hidden" || name === "selection") { stopRecording(true, true); endReveal(); queuedEnter = false; }
  if (name === "preferencesChanged") {
    const c = payload.clipboard;
    if (page === "preference" || page === "onboarding") {
      document.querySelectorAll("[data-setting]").forEach(el=>{
        const value=el.dataset.setting.split(".").reduce((obj,k)=>obj?.[k],payload);
        if(value===undefined)return;
        if(el.classList.contains("shortcut-recorder")){if(el!==activeRecorder)renderShortcut(el,String(value||""));}
        else if(el.type==="checkbox")el.checked=value;
        else if(document.activeElement!==el)el.value=Array.isArray(value)?value.join("\n"):value;
      });
      syncShortcutSummaries(payload);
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
      filters.group.replaceChildren(...doc.querySelector("[name=group]").children);
      if ([...filters.group.options].some(o=>o.value===saved)) filters.group.value=saved;
      updateTooltips();
      refresh(true);
    }).catch(()=>toast(en?"Unable to load groups":"读取分组失败"));
  }
  if (name === "changed" && $("#menu")) send({action:"close"});
  if (name === "visible" && panel) {if(panel.dataset.top==="true"){scroller.scrollTop=0;filters.offset.value="0";}
    if(panel.dataset.category!=="preserve")filters.tab.value=panel.dataset.category;
    if(panel.dataset.range==="favorite")filters.tab.value="favorite";
    else if(panel.dataset.range==="all"&&filters.tab.value==="favorite")filters.tab.value="all";
    if(panel.dataset.group!=="preserve")filters.group.value=panel.dataset.group.replace(/^group:/,"").replace(/^all$/,"");
    updateTooltips();
    currentTab=filters.tab.value;if(panel.dataset.focus==="true")filters.q.focus();}
  if (name === "hidden" && filters && panel.dataset.clear==="true") { filters.q.value=""; updateTooltips(); }
  if (name === "historyChanged" && page === "clipboard") clearTimeout(hoverTimer);
  window.htmx?.trigger(document.body,name,{value:payload});
}
window.addEventListener("vitropaste", e => receive(e.detail));
window.chrome?.webview?.addEventListener("message", e => receive(e.data));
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
  if ($("#menu") || (preview && !panel)) htmx.trigger(document.body,"selection");
  if(panel) refresh();
}
function pick(id) {
  if (glintTarget && (!glintTarget.isConnected || glintTarget.dataset.id !== id)) clearGlint();
  selected=id||"";
  for (const row of scroller.querySelectorAll(".record")) {
    const active = row.dataset.id === selected;
    row.classList.toggle("selected", active);
    row.setAttribute("aria-current", String(active));
    for (const button of row.querySelectorAll(".record-actions button")) button.tabIndex = active ? 0 : -1;
  }
}
function refresh(reset=false) {
  if(!filters)return;
  if(reset){pendingIndex=null;closePreview();searchDirty=false;preserveSelection=false;scroller.scrollTop=0;filters.offset.value="0";selected="";}
  window.htmx?.trigger(document.body,"refreshHistory");
}
function updateScrollMask() {
  scroller.toggleAttribute("data-above", scroller.scrollTop > 1);
  scroller.toggleAttribute("data-below", scroller.scrollHeight - scroller.clientHeight - scroller.scrollTop > 1);
}
if (scroller) new ResizeObserver(updateScrollMask).observe(scroller);
function layout() {
  const r=$(".range");if(!r||!scroller)return;
  const total=Number(r.dataset.total),offset=Number(r.dataset.offset),cards=[...r.querySelectorAll(".record")];
  rangeHeight=Number(r.dataset.height);
  r.style.setProperty("--row-height",rangeHeight+"px");r.style.setProperty("--lines",r.dataset.lines);
  r.style.setProperty("--image-height",r.dataset.imageHeight+"px");
  r.querySelector(".before").style.height=offset*rangeHeight+"px";
  r.querySelector(".after").style.height=Math.max(0,total-offset-cards.length)*rangeHeight+"px";
  updateScrollMask();
  if (!total) selected="";
  const next = pendingIndex === null ? null : cards[pendingIndex - offset];
  const active = next || cards.find(row => row.dataset.id === selected)
    || (!preserveSelection || !selected ? cards[0] : null);
  pick(active?.dataset.id || (preserveSelection ? selected : ""));
  if (next) focusRecord(next);
  else if (restoreRecordFocus && document.activeElement === document.body) {
    (active || scroller).focus({preventScroll:true});
  }
  restoreRecordFocus = false;
  preserveSelection = false;
  pendingIndex = null;
}
document.addEventListener("htmx:beforeSwap", e => {
  if (e.detail.target.id === "history") restoreRecordFocus = !!document.activeElement.closest(".record");
});
document.addEventListener("htmx:beforeRequest", e => {
  if (e.detail.target.id === "history") historyRequest = e.detail.xhr;
});
document.addEventListener("htmx:afterRequest", e => {
  if (e.detail.xhr === historyRequest) {
    historyRequest = null;
    if (e.detail.failed) {queuedEnter=false; searchDirty=true;}
  }
});
for (const name of ["htmx:sendError","htmx:timeout"]) {
  document.addEventListener(name, e => {
    if(e.detail.target?.id==="history"){queuedEnter=false;searchDirty=true;}
  });
}
document.addEventListener("htmx:afterSwap", e => {
  decorate();
  if(e.detail.target.id==="plugins")initShortcutRecorders();
  if (e.detail.target.id !== "history") return;
  layout();
  if (previewID && !Array.from(scroller.querySelectorAll(".record")).some(row => row.dataset.id === previewID)) closePreview();
  if (queuedEnter && !searchDirty && e.detail.xhr === historyRequest) {
    queuedEnter=false;
    if(selected)send({action:"paste",id:selected});
  }
});
document.addEventListener("htmx:responseError",()=>toast(en?"Unable to load local data":"读取本地数据失败"));
filters?.addEventListener("submit",e=>{e.preventDefault();refresh(true);});
function scheduleSearch(delay=100) {
  searchDirty=true;
  queuedEnter=false;
  const clearSearch=filters.querySelector(".search-clear");
  if(clearSearch)clearSearch.hidden=!filters.q.value;
  clearTimeout(debounce);
  debounce=setTimeout(()=>refresh(true),delay);
}
filters?.addEventListener("input",e=>{
  const clearSearch=filters.querySelector(".search-clear");
  if(clearSearch)clearSearch.hidden=!filters.q.value;
  searchDirty=true;
  queuedEnter=false;
  if(e.isComposing)return;
  clearTimeout(debounce);
  debounce=setTimeout(()=>refresh(true),100);
});
filters?.addEventListener("compositionend",()=>scheduleSearch(60));
filters?.q?.addEventListener("search",()=>scheduleSearch(0));
filters?.addEventListener("change",()=>{currentTab=filters.tab.value;updateTooltips();refresh(true);});
scroller?.addEventListener("scroll",()=>{
 if (scrollFrame) return;
 scrollFrame=requestAnimationFrame(()=>{
 scrollFrame=0;
  updateScrollMask();
  const r=$(".range");if(!r)return;
  closePreview();
  const first=Math.floor(scroller.scrollTop/rangeHeight),offset=Number(r.dataset.offset),count=r.querySelectorAll(".record").length;
  if ((first<offset+2 && offset>0)||(first+Math.ceil(scroller.clientHeight/rangeHeight)>offset+count-3 && offset+count<Number(r.dataset.total))) {
    const next=Math.max(0,first-6);if(next!==Number(filters.offset.value)){filters.offset.value=next;preserveSelection=true;refresh();}
  }
 });
},{passive:true});
function activeID(el) { return el?.closest("[data-id]")?.dataset.id || $(".menu")?.dataset.id || selected; }
function confirmAction(message) {
  const box=$("#confirm");box.querySelector("p").textContent=message;
  return new Promise(resolve=>{box.addEventListener("close",()=>resolve(box.returnValue==="ok"),{once:true});box.returnValue="cancel";box.showModal();});
}
async function act(b) {
  let action=b.dataset.action;const id=activeID(b);
  if (action==="clearSearch") {
    filters.q.value = "";
    queuedEnter = false;
    clearTimeout(debounce);
    updateTooltips();
    filters.q.focus();
    refresh(true);
    return;
  }
  if (action==="clearGroup" || action==="clearFilters") {
    filters.group.value = "";
    if (action === "clearFilters") {
      filters.q.value = "";
      filters.tab.value = "all";
      currentTab = "all";
    }
    queuedEnter = false;
    clearTimeout(debounce);
    updateTooltips();
    filters.q.focus();
    refresh(true);
    return;
  }
  if (action==="toggleFavorites") {
    filters.tab.value = filters.tab.value === "favorite" ? "all" : "favorite";
    currentTab = filters.tab.value;
    queuedEnter = false;
    clearTimeout(debounce);
    updateTooltips();
    refresh(true);
    return;
  }
  if (action==="permission") {
    document.querySelectorAll(".permission-state").forEach(el => el.textContent=en?"Checking paste permission…":"正在检查粘贴权限…");
  }
  const mode = b.dataset.mode || $(".menu")?.dataset.tab || currentTab;
  if(b.dataset.confirm && !(await confirmAction(b.dataset.confirm)))return;
  if(action==="editNote"&&!$("#note")){send({action:"window",window:panel.dataset.menu,id,mode:currentTab});return;}
  if(action==="editNote") {$("#note").hidden=false;$('[data-action="note"]').hidden=false;$("#note").focus();return;}
  if(action==="preview" && panel){openPreview(id);return;}
  if(action==="menu"){send({action:"window",window:panel.dataset.menu,id,mode:currentTab});return;}
  send({action,id,window:b.dataset.window,plain:b.dataset.plain==="true",confirmed:!!b.dataset.confirm,
        field:b.dataset.field,mode,value:action==="note"?$("#note").value:b.dataset.value});
}
document.addEventListener("click", e=>{
  if(e.target.closest("#confirm"))return;
  const b=e.target.closest("[data-action]");if(b){e.preventDefault();act(b);return;}
  const row=e.target.closest(".record");if(row){pick(row.dataset.id);if(panel.dataset.click.startsWith("singleClick"))send({action:panel.dataset.click.endsWith("Paste")?"paste":"copy",id:selected});}
});
document.addEventListener("dblclick",e=>{
  if(e.target.closest("#preview") && !e.target.closest("button,select,a,input,textarea")) {
    const id = preview.querySelector("[data-preview-id]")?.dataset.previewId;
    if (id) { e.preventDefault(); send({action:"paste", id}); }
    return;
  }
  if(e.target.closest("button")||!e.target.closest(".record")||!panel.dataset.click.startsWith("doubleClick"))return;
  send({action:panel.dataset.click.endsWith("Paste")?"paste":"copy",id:activeID(e.target)});
});
document.addEventListener("auxclick",e=>{if(e.button!==1||!e.target.closest(".record")||panel.dataset.middle==="disabled")return;
  const mode=panel.dataset.middle;send({action:mode.includes("Paste")?"paste":"copy",id:activeID(e.target),plain:mode.endsWith("Plain")});});
document.addEventListener("contextmenu",e=>{if(e.target.closest(".record")){e.preventDefault();pick(activeID(e.target));send({action:"window",window:panel.dataset.menu,id:selected,mode:currentTab});}});
document.addEventListener("dragstart",e=>{if(e.target.closest(".record")){e.preventDefault();clearTimeout(hoverTimer);send({action:"drag",id:activeID(e.target)});}});
document.addEventListener("pointerover",e=>{
  if (e.target.closest(".record-actions")) { clearTimeout(hoverTimer); return; }
  const row=e.target.closest(".record");if(!row||row.contains(e.relatedTarget))return;
  clearTimeout(hoverTimer);
  if (row.dataset.id === previewID) { keepPreview(); return; }
  if (row.dataset.kind === "image" && panel.dataset.hoverImage === "true") {
    hoverTimer = setTimeout(() => openPreview(row.dataset.id), Number(panel.dataset.delay.slice(2)));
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
  preview.addEventListener("pointerleave", () => { if (previewID) closePreview(); });
  panel.addEventListener("pointermove", e => {
    if (!previewID) return;
    if (preview.contains(e.target) || e.target.closest(".record")?.dataset.id === previewID) keepPreview();
    else scheduleDismiss();
  });
  panel.addEventListener("pointerleave", () => { clearTimeout(hoverTimer); scheduleDismiss(); });
}
function focusRecord(row) {
  if (document.activeElement === filters.q) {
    $("#selection-status").textContent = row.querySelector(".record-body").textContent.trim().slice(0, 100);
  } else {
    row.focus({preventScroll:true});
  }
  row.scrollIntoView({block:"nearest"});
}
function navigate(key){
  if ($("#confirm").open) return false;
  if(key==="Escape"){if(previewID)closePreview();else send({action:"close"});return true;}
  if(!panel)return false;
  const rows=[...document.querySelectorAll(".record")],idx=rows.findIndex(e=>e.dataset.id===selected);
  if(key==="ArrowDown"||key==="ArrowUp"){
    const step=key==="ArrowDown"?1:-1,n=idx+step;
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
  if(key==="Enter" && (searchDirty || historyRequest)){
    queuedEnter=true;
    if(searchDirty){clearTimeout(debounce);refresh(true);}
    return true;
  }
  if(!selected)return false;
  if(key==="Enter"){send({action:"paste",id:selected});return true;}
  if(key===" "&&panel.dataset.space==="true"){if(previewID===selected)closePreview();else openPreview(selected);return true;}
  if(key==="Delete"||key==="Backspace"){
    const id = selected, mode = currentTab;
    confirmAction(en?"Delete this record?":"删除这条记录？").then(ok => {
      if (ok) send({action:"delete", id, confirmed:true, mode});
    });
    return true;
  }
  return false;
}
const editing=el=>!!el?.closest?.("input:not([type=hidden]),textarea,select,[contenteditable],dialog");
document.addEventListener("pointerdown",e=>{if(e.button===0 && e.target.closest(".toolbar,.dialog-page header") && !e.target.closest("button,input,select,a,label,textarea")){e.preventDefault();send({action:"dragPanel"});}if(editing(e.target))send({action:"editBegin"});});
document.addEventListener("focusin",e=>{if(editing(e.target))send({action:"editBegin"});});
document.addEventListener("focusout",e=>{if(editing(e.target)&&!editing(e.relatedTarget))send({action:"editEnd"});});
document.addEventListener("keydown",e=>{if(panel && !e.isComposing && !$("#confirm").open && ((e.metaKey||e.ctrlKey)&&e.key.toLowerCase()==="f" || e.key==="/"&&!editing(e.target))){e.preventDefault();filters.q.focus();return;}
 if(e.isComposing||e.keyCode===229||$("#confirm").open||e.metaKey||e.ctrlKey||e.altKey)return;
  if(e.target.closest("button,a") && ["Enter"," "].includes(e.key))return;
  if(editing(e.target)&&!(e.target===filters?.q&&["ArrowDown","ArrowUp","Escape","Enter"].includes(e.key)))return;if(navigate(e.key))e.preventDefault();});
function sendSetting(path, value) {
  const patch = {}; let at = patch; const keys = path.split(".");
  keys.slice(0, -1).forEach(k => { at[k] = {}; at = at[k]; });
  at[keys.at(-1)] = value;
  send({action: "settings", patch});
}
document.addEventListener("change",e=>{
  const el=e.target;if(el.id==="preview-mode" && panel){loadPreview(el.value);return;}
  if(el.id==="preview-mode"){htmx.ajax("GET","/fragments/preview?mode="+encodeURIComponent(el.value),{target:"#preview",swap:"innerHTML"});return;}
  if(!el.dataset.setting || !el.reportValidity())return;
  let value=el.type==="checkbox"?el.checked:el.type==="number"?Number(el.value):el.value;
  if(el.dataset.list)value=el.value.split(/\r?\n/).map(s=>s.trim()).filter(Boolean);
  sendSetting(el.dataset.setting, value);
});
document.addEventListener("submit",async e=>{
  const form=e.target;if(!form.dataset.command)return;e.preventDefault();
  const values=Object.fromEntries(new FormData(form));
  if((form.dataset.command==="import"&&values.mode==="overwrite"||form.dataset.command==="move")&&
      !(await confirmAction(en?"Replace the selected data location with this history?":"确认替换目标数据并切换？")))return;
  send({...values,action:form.dataset.command,id:form.dataset.id,flag:values.flag==="on",confirmed:true});
  if(form.password)form.password.value="";
});
const floating = !panel && (preview || $("#menu"));
const geometry = new ResizeObserver(() => {
  const bounds = (floating.querySelector(".menu") || floating).getBoundingClientRect();
  send({action:"geometry", rect:{x:bounds.x,y:bounds.y,width:bounds.width,height:bounds.height}});
});
if(floating) geometry.observe(floating);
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
let glintFrame = 0, glintTarget, pointerX = 0;
function clearGlint() {
  cancelAnimationFrame(glintFrame);
  glintFrame = 0;
  glintTarget?.style.removeProperty("--mx");
  glintTarget = null;
}
scroller?.addEventListener("pointermove", event => {
  if (event.pointerType !== "mouse" || event.buttons || $("#confirm").open) return;
  const card = event.target.closest(".record");
  if (card && card.dataset.id !== selected) {
    const focusedRow = document.activeElement.closest(".record");
    pendingIndex = null;
    pick(card.dataset.id);
    if (focusedRow && focusedRow !== card) scroller.focus({preventScroll:true});
  }
  if (card !== glintTarget) clearGlint();
  if (!card || reducedMotion.matches) return;
  glintTarget = card;
  pointerX = event.clientX;
  if (!glintFrame) glintFrame = requestAnimationFrame(() => {
    glintFrame = 0;
    card.style.setProperty("--mx", (pointerX - card.getBoundingClientRect().left) + "px");
  });
});
scroller?.addEventListener("pointerleave", clearGlint);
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
for(const event of ["pointerup","pointercancel","lostpointercapture","focusout"])document.addEventListener(event,endReveal);
window.addEventListener("blur",endReveal);
document.addEventListener("keydown",e=>{if(e.target.id==="reveal" && [" ","Enter"].includes(e.key)){e.preventDefault();if(!e.repeat)reveal(e.target);}});
document.addEventListener("keyup",e=>{if(e.target.id==="reveal")endReveal();});

/* 双端统一的快捷键录制器（macOS 键帽符号 / Windows 键帽文字，使用 e.code 避开 Option 死键与输入法干扰） */
const isMac = root.dataset.platform === "darwin";
let activeRecorder = null;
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
      toast(en ? "This shortcut is already in use" : "该快捷键与另一项重复");
      return;
    }
  }
  const previous = rec.dataset.value || "";
  stopRecording(false, false);
  renderShortcut(rec, value);
  if (value === previous) {
    send({action: "shortcutRecord", flag: false});
    return;
  }
  send({action: "shortcutRecord", flag: false});
  if(rec.dataset.setting.startsWith("plugin/"))send({action:"pluginShortcut",id:rec.dataset.setting.slice(7),value});
  else sendSetting(rec.dataset.setting, value);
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
send({action:"ready"});
