async page => {
  page.setDefaultTimeout(4000);
  await page.setViewportSize({width:966,height:595});
  const errors = [];
  page.on("pageerror",e => errors.push(e.message));
  const check = (ok,name) => {if (!ok) throw new Error(name+" / "+errors.join(" | "));};
  const send = name => page.evaluate(name => window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name}})),name);
  const glass = style => page.evaluate(payload=>{
    window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name:"glassStyle",payload}}));
  },style);
  const windowsGlass = async (style, live=true) => {
    await page.evaluate(payload=>{
      document.documentElement.dataset.platform="windows";
      window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name:"liveBackdrop",payload}}));
    },live);
    await glass(style);
  };
  const events = () => page.evaluate(()=>window.sent.filter(m=>m.action==="paste").map(m=>m.id));
  const picked = () => page.locator(".record.selected").getAttribute("data-id");
  const index = i => page.locator('.record.selected[data-index="'+i+'"]').waitFor();
  const row = i => page.locator('.record[data-index="'+i+'"]');
  await page.addInitScript(()=>{
    window.sent=[];
    window.webkit={messageHandlers:{vitropaste:{postMessage:s=>window.sent.push(JSON.parse(s))}}};
  });
  await page.reload();
  await index(0);
  const first=await picked();
  const aiButton = row(0).locator(".record-actions .vision-button");
  check(await aiButton.getAttribute("data-action")==="visionManage","existing description");
  await page.waitForFunction(()=>!document.querySelector(".htmx-settling"));
  await aiButton.click();
  await page.locator("#preview .vision-text").waitFor();
  check(await page.locator("#preview button:visible").evaluateAll(buttons=>{
    const tops=buttons.map(b=>b.getBoundingClientRect().top);
    const expected=["loupe","crop","markup","visionStart","visionEditOpen","copy","paste","visionRemove"];
    return buttons.map(b=>b.dataset.action).join()===expected.join() && Math.max(...tops)-Math.min(...tops)<1;
  }),"image actions wrapped after description");
  await page.screenshot({path:"vision.png",animations:"disabled"});
  await page.locator('[data-action=visionEditOpen]').click();
  await page.locator(".vision-editor textarea").fill("新的描述");
  await page.locator('[data-action=visionEdit]').click();
  check(await page.evaluate(()=>sent.some(m=>m.action==="visionEdit"&&m.index===0&&m.value==="新的描述")),"edit image description");
  await page.evaluate(()=>{
    const edit=sent.findLast(m=>m.action==="visionEdit");
    window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name:"visionEditResult",payload:{RequestID:edit.requestID}}}));
  });
  await page.locator("#preview [data-action=visionRemove]").click();
  check(await page.evaluate(()=>sent.some(m=>m.action==="visionRemove"&&m.index===0)),"remove description");
  await page.keyboard.press("Escape");
  await page.mouse.move(2,2);
  await row(0).focus();
  await page.evaluate(()=>document.documentElement.style.background="linear-gradient(120deg,#b3cce4,#eaeef8 52%,#ffc198)");
  await page.keyboard.press("ArrowDown");
  await page.waitForTimeout(200);
  await glass("regular");
  await page.screenshot({path:"light.png"});
  // 用白底模拟最亮的原生玻璃，取同一条记录右侧空白处，避免文字和阴影影响亮度。
  await index(1);
  const previous = await page.evaluate(()=>{
    const el=document.documentElement;
    const state={platform:el.dataset.platform,theme:el.dataset.theme,background:el.style.background};
    Object.assign(el.dataset,{platform:"darwin",theme:"light"});
    el.style.background="white";
    return state;
  });
  const clip=await row(1).evaluate(el=>{
    const r=el.getBoundingClientRect();
    return {x:Math.floor(r.right-80),y:Math.floor(r.top+r.height/2),width:4,height:4};
  });
  const sampleRow=async()=>{
    const png=await page.screenshot({clip,animations:"disabled"});
    return page.evaluate(async bytes=>{
      const bitmap=await createImageBitmap(new Blob([new Uint8Array(bytes)],{type:"image/png"}));
      const ctx=document.createElement("canvas").getContext("2d");
      ctx.drawImage(bitmap,0,0,1,1);
      const [r,g,b]=ctx.getImageData(0,0,1,1).data;
      return (r+g+b)/3;
    },Array.from(png));
  };
  for (const style of ["", "regular", "clear", "frosted"]) {
    await glass(style);
    if (style) await page.keyboard.press("ArrowDown");
    await index(1);
    const selectedLight=await sampleRow();
    await page.keyboard.press("ArrowUp");
    await index(0);
    const panelLight=await sampleRow();
    check(panelLight>=225 && panelLight<=240 && selectedLight-panelLight>=6,
      "macOS white backdrop "+style+": panel="+panelLight+" selected="+selectedLight);
    const native = style==="regular" || style==="clear";
    check(await page.locator("#panel").evaluate(el=>getComputedStyle(el).backgroundImage==="none")===native,
      "unexpected glass overlay "+style);
  }
  await glass("clear");
  await page.evaluate(()=>document.documentElement.dataset.theme="dark");
  check(await page.locator("#panel").evaluate(el=>{
    const css=getComputedStyle(el);
    return css.backgroundImage==="none" && css.backgroundColor==="rgba(0, 0, 0, 0)";
  }),"dark glass covered by a CSS fill");
  // 用各样式在白底上的估算值模拟 WebView 下层。实际桌面采样仍需真机验收。
  for (const [style,grey] of [["regular",231],["clear",237],["frosted",231]]) {
    await windowsGlass(style);
    await page.evaluate(grey=>{
      const el=document.documentElement;
      el.dataset.theme="light";
      el.style.background="rgb("+[grey,grey,grey].join(",")+")";
    },grey);
    await page.keyboard.press("ArrowDown");
    await index(1);
    const selectedLight=await sampleRow();
    await page.keyboard.press("ArrowUp");
    await index(0);
    const panelLight=await sampleRow();
    check(panelLight>=225 && panelLight<=240 && selectedLight-panelLight>=6,
      "Windows white backdrop "+style+": panel="+panelLight+" selected="+selectedLight);
    await page.evaluate(()=>document.documentElement.dataset.theme="dark");
    const css = await page.locator("#panel").evaluate(el=>{
      const style=getComputedStyle(el);
      return {panel:style.backgroundImage,time:style.getPropertyValue("--timestamp")};
    });
    check((css.panel==="none")===(style!=="frosted"),"Windows dark overlay "+style);
    check(css.time.includes(style==="clear"?"80%":"70%"),"Windows timestamp "+style);
  }
  await windowsGlass("");
  check(await page.locator("#panel").evaluate(el=>getComputedStyle(el).backgroundImage!=="none"),"missing basic blur overlay");
  await windowsGlass("",false);
  check(await page.locator("#panel").evaluate(el=>getComputedStyle(el).getPropertyValue("--row-selected").includes("17%")),"missing solid overlay");
  await page.evaluate(({platform,theme,background})=>{
    const el=document.documentElement;
    delete el.dataset.glassStyle;
    delete el.dataset.liveBackdrop;
    Object.assign(el.dataset,{platform,theme});
    el.style.background=background;
  },previous);
  check(await page.locator(".record-actions:not([inert])").count()===1,"action scopes");
  check(await page.locator("p.monospace").first().evaluate(p=>getComputedStyle(p).fontSize)==="12.5px","monospace");
  await page.keyboard.press("Space");
  await page.locator("#preview .preview-image").waitFor();
  await page.mouse.move(125,480);
  await page.waitForTimeout(300);
  await index(0);
  check(await page.locator("#preview").isVisible(),"manual preview dismissed");
  const current=await picked();
  await page.locator('[data-preview-id="'+current+'"]').waitFor({state:"attached"});
  await page.keyboard.press("Enter");
  await page.locator("#preview .preview-image").dblclick();
  check(JSON.stringify(await events())===JSON.stringify([current,current]),"preview and paste differ");
  // 手动预览图片后点文字，旧浮层应消失，不能跟着选中项打开文字浮层。
  await row(1).click({position:{x:55,y:22}});
  await index(1);
  check(!await page.locator("#preview").isVisible(),"clicking a text record kept the preview open");
  const text=await picked();
  await page.keyboard.press("Space");
  await page.evaluate(id=>window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name:"openPreview",payload:id}})),text);
  await page.keyboard.press("ArrowDown");
  await index(2);
  await page.keyboard.press("Space");
  const link=await picked();
  check(!await page.evaluate(ids=>sent.some(m=>m.action==="selectPreview"&&ids.includes(m.id)),[text,link]) &&
    !await page.locator("#preview").isVisible(),"text or link preview was requested");
  await page.keyboard.press("ArrowUp");
  await page.keyboard.press("ArrowUp");
  await index(0);
  await page.keyboard.press("Space");
  await page.locator("#preview .preview-image").waitFor();
  await page.keyboard.press("ArrowDown");
  await index(1);
  check(!await page.locator("#preview").isVisible() && (await events()).length===2,"keyboard switch opened text or pasted");
  await page.mouse.move(1,1);
  await send("hidden"); await send("visible");
  await index(0);
  // 让滚动请求悬而未决，回车发出时旧记录仍在 DOM 中，但已不在视口。
  let release;
  const gate = new Promise(resolve=>{release=resolve;});
  await page.route("**/fragments/list?*",async route=>{await gate;await route.continue();},{times:1});
  const waiting=page.waitForRequest(r=>r.url().includes("fragments/list?"));
  await page.locator("#scroll").evaluate(el=>el.scrollTop=27*106);
  await waiting;
  await page.keyboard.press("Enter");
  release();
  await page.waitForFunction(()=>!document.querySelector(".htmx-request"));
  check(await page.locator(".record.selected").count()===1 && await picked()===first && (await events()).length===2,"in-flight recovery");
  for (const n of [27,100,990]) {
    await page.evaluate(n=>document.querySelector("#scroll").scrollTop=n*106,n);
    await row(n).waitFor();
    await page.waitForFunction(()=>!document.querySelector(".record.selected") && !document.querySelector(".htmx-request"));
    const count=(await events()).length;
    await page.keyboard.press("Enter");
    await index(0);
    await page.evaluate(()=>document.activeElement.dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",repeat:true,bubbles:true})));
    check((await events()).length===count,"offscreen paste");
    await page.keyboard.press("Enter");
    check((await events()).length===count+1 && (await events()).at(-1)===first,"restored target");
  }
  await row(0).hover({position:{x:80,y:28}});
  await row(0).locator(".record-actions").hover();
  await row(0).hover({position:{x:80,y:28}});
  await page.locator("#preview .preview-image").waitFor();
  await page.keyboard.press("Escape");
  await page.mouse.move(5,5);
  for(let i=0;i<4;i++) await page.keyboard.press("ArrowDown");
  await index(4);
  check(await page.locator("#scroll").evaluate(el=>parseFloat(el.style.getPropertyValue("--fade-bottom"))<=1),"bottom mask");
  await page.evaluate(()=>{
    const el=document.documentElement;
    Object.assign(el.dataset,{theme:"dark",platform:"windows",liveBackdrop:"true"});
    el.style.background="linear-gradient(120deg,#263652,#37394b 52%,#633738)";
  });
  await page.mouse.move(398,507);
  await page.waitForTimeout(200);
  check(await page.locator(".record.selected.reflecting").count()===1,"missing pointer reflection");
  await page.screenshot({path:"dark.png"});
  await page.emulateMedia({reducedMotion:"reduce"});
  await page.mouse.move(480,510);
  await page.waitForFunction(()=>!document.querySelector(".reflecting"));
  await page.mouse.move(5,5);
  await page.locator(".search-field").click({position:{x:12,y:15}});
  check(await page.evaluate(()=>document.activeElement.name==="q"&&!sent.some(m=>m.action==="dragPanel")),"search drag");
  const q=page.locator('[name="q"]');
  await q.fill("record 0088");
  const count=(await events()).length;
  await q.press("Enter");
  await page.waitForFunction(n=>sent.filter(m=>m.action==="paste").length===n+1,count);
  check((await events()).at(-1)===await picked() && (await row(0).textContent()).includes("0088"),"queued enter");
  await q.fill("record 0089");
  await q.evaluate(input=>{
    input.dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",bubbles:true}));
    window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name:"hidden"}}));
  });
  await page.locator("#panel").evaluate(panel=>panel.dataset.category="link");
  await send("visible");
  await page.locator('.range[data-total="1"] .semantic-row').waitFor();
  check((await events()).length===count+1,"hidden search pasted");
  await page.locator('[data-action="toggleFavorites"]').click();
  await page.locator(".empty").waitFor();
  await page.locator('[data-action="toggleFavorites"]').click();
  await page.locator(".semantic-row").waitFor();
  check(await page.locator(".category-clear").isVisible(),"lost category");
  let requests=0;
  page.on("request",r=>{if(r.url().includes("/fragments/list"))requests++;});
  await page.locator("select[name=group]").selectOption({index:1});
  await page.waitForTimeout(250);
  check(requests===1,"repeated group query "+requests);
  await page.setViewportSize({width:460,height:390});
  check(await page.locator(".toolbar").evaluate(el=>el.scrollWidth<=el.clientWidth),"narrow toolbar");
  await page.screenshot({path:"narrow.png"});
  await send("hidden");
  await page.locator("#panel").evaluate(panel=>Object.assign(panel.dataset,{category:"files",group:"all"}));
  await send("visible");
  await page.locator('.range[data-total="3"] [data-kind="files"]').first().waitFor();
  check((await page.locator(".category-clear").textContent())==="文件","file category");
  const waitForImage = selector => page.waitForFunction(sel=>document.querySelector(sel)?.naturalWidth>0,selector);
  await waitForImage('[data-index="0"] .record-image');
  await waitForImage('[data-index="2"] .file-thumbnail');
  await row(1).locator(".record-image").waitFor({state:"detached"});
  check(await row(1).locator(".file-chip").isVisible() && !(await row(0).locator(".file-chip").isVisible()),"file chip fallback");
  check((await row(0).locator(".meta-kind").textContent())==="文件" && (await row(0).textContent()).includes("封面.PNG"),"lost file identity");
  await page.screenshot({path:"files.png"});
  await row(0).hover({position:{x:25,y:25}});
  await waitForImage("#preview .preview-image");
  await page.mouse.move(2,2);
  await page.locator("#preview").waitFor({state:"hidden"});
  await row(0).focus();
  await page.keyboard.press("Space");
  await waitForImage("#preview .preview-image");
  check(!(await page.locator("#preview pre").isVisible()),"path obscures file image");
  await page.screenshot({path:"file-preview.png"});
  const fileID=await picked();
  await page.locator("#preview .preview-image").dblclick();
  check((await events()).at(-1)===fileID,"pasted a different file");
  await page.keyboard.press("ArrowDown");
  await page.locator("#preview pre").filter({hasText:"已移走.JPG"}).waitFor();
  await page.locator("#preview .preview-image").waitFor({state:"detached"});
  check((await page.locator("#preview .vision-text").textContent())==="离线描述","lost offline description");
  check(await page.locator("#preview [data-action=visionRemove]").isVisible(),"cannot remove offline description");
  await page.keyboard.press("ArrowDown");
  await page.locator("#preview pre").filter({hasText:"说明.txt"}).waitFor();
  await waitForImage("#preview .preview-image");
  const pictures = page.locator("#preview .preview-image");
  check(await pictures.count()===2,"multi-image file list");
  await page.locator("#preview [data-action=nextImage]").first().click();
  check(await page.locator("#preview [data-action=nextImage]").last().evaluate(b=>b===document.activeElement),"next file focus");
  await page.locator("#preview [data-action=previousImage]").last().click();
  check(await page.locator("#preview [data-action=previousImage]").first().evaluate(b=>b===document.activeElement),"previous file focus");
  await page.locator("#preview [data-action=visionStart]").first().click();
  check(await page.evaluate(()=>sent.some(m=>m.action==="visionStart"&&m.index===1)),"wrong file index");
  await page.keyboard.press("Escape");
  await page.goto(page.url().replace(/\/$/,"/preference"));
  check(!(await page.content()).includes("never-render-this-key"),"key leaked in preferences");
  await page.setViewportSize({width:760,height:610});
  await glass("regular");
  await page.screenshot({path:"appearance.png",animations:"disabled"});
  {
    const choice = style=>page.locator('.glass-choices label').filter({has:page.locator('[value="'+style+'"]')});
    const slider = page.locator("[data-glass-tint]:visible");
    check(await choice("regular").locator("input").isChecked() && await slider.inputValue()==="20","regular glass default");
    await choice("clear").click();
    check(await slider.inputValue()==="65" && await page.evaluate(()=>sent.some(m=>m.patch?.appearance?.glassStyle==="clear")),"clear glass switch");
    await slider.press("ArrowRight");
    check(await slider.getAttribute("aria-valuetext")==="66%" && await page.evaluate(()=>
      sent.some(m=>m.action==="previewGlassTint" && m.mode==="clear" && m.value==="66") &&
      sent.some(m=>m.action==="settings" && m.patch.appearance?.clearGlassTint===66)),"clear tint preview and save");
    await choice("frosted").click();
    check(await slider.count()===0,"frosted tint slider");
    await choice("frosted").locator("input").press("ArrowLeft");
    check(await slider.inputValue()==="66","clear tint not retained");
    await page.locator(".tint-default:visible").click();
    check(await slider.inputValue()==="65" && await page.evaluate(()=>sent.at(-1).patch.appearance.clearGlassTint===65),"reset clear tint");
    await slider.evaluate(el=>{
      el.dispatchEvent(new PointerEvent("pointerdown",{bubbles:true}));
      el.value="67";
      el.dispatchEvent(new Event("input",{bubbles:true}));
      el.dispatchEvent(new PointerEvent("pointerup",{bubbles:true}));
    });
    check(await slider.inputValue()==="65","pointer did not snap");
    await slider.press("ArrowLeft");
    check(await slider.inputValue()==="64","keyboard stuck in detent");
    const sound=page.locator('[role=switch][data-setting="clipboard.feedback.copySound"]');
    await sound.press("Space");
    check(!await sound.isChecked() && await page.evaluate(()=>sent.at(-1).patch.clipboard.feedback.copySound===false),"switch lost native keyboard semantics");
    check(await page.locator(".glass-choices").evaluate(el=>getComputedStyle(el,"::before").transitionDuration==="0s"),"reduced motion segment");
    await choice("regular").click();
    check(await slider.inputValue()==="20","regular tint overwritten");
    const platform=await page.evaluate(()=>document.documentElement.dataset.platform);
    for (const live of [true,false]) {
      await windowsGlass("",live);
      check(await page.locator(".glass-fallback").isVisible() && !await page.locator(".glass-choices").isVisible() && !await slider.count(),"Windows fallback controls");
      check((await page.locator(".glass-fallback").innerText()).includes(live?"基础模糊":"不透明"),"Windows fallback reason");
    }
    await windowsGlass("regular");
    check(await choice("regular").locator("input").isChecked() && await slider.inputValue()==="20","Windows recovered preferences");
    await choice("clear").click();
    await windowsGlass("clear");
    await slider.evaluate(el=>{
      el.value="77";
      el.dispatchEvent(new Event("input",{bubbles:true}));
    });
    check(await page.evaluate(()=>sent.at(-1).action==="previewGlassTint" && sent.at(-1).value==="77" &&
      !sent.some(m=>m.patch?.appearance?.clearGlassTint===77)),"Windows preview saved too early");
    await page.evaluate(()=>window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name:"preferencesChanged",
      payload:{appearance:{language:"zh-CN",glassStyle:"regular",regularGlassTint:20,clearGlassTint:65},clipboard:{}}}})));
    await windowsGlass("regular");
    check(await choice("regular").locator("input").isChecked() && await slider.inputValue()==="20" &&
      await page.locator('[data-glass-tint="clear"]').inputValue()==="65","Windows preview rollback");
    await page.evaluate(platform=>{document.documentElement.dataset.platform=platform;},platform);
    if (platform==="darwin") {
      await glass("");
      check(await page.locator(".glass-fallback").isVisible() && !await page.locator(".glass-choices").isVisible() && !await slider.count(),"HUD controls");
    }
    await glass("regular");
  }
  await page.locator("#vision-settings summary").click();
  check(await page.locator("#vision-form [name=api]").inputValue()==="responses" &&
        await page.locator("#vision-form [name=baseURL]").inputValue()==="https://api.deepseek.com" &&
        await page.locator("#vision-form [name=model]").inputValue()==="deepseek-flash","DeepSeek defaults");
  await page.locator("#vision-form [name=password]").fill("test-test-test");
  await page.locator("#build-tab").click();
  check(await page.locator("#build-info").isVisible() && !await page.locator("#settings-panel").isVisible(),"build tab");
  check(await page.locator("#build-info").evaluate(el=>el.textContent.includes("Go") && el.scrollWidth<=el.clientWidth),"build info layout");
  await page.locator('[data-action="checkUpdate"]').click();
  check(await page.evaluate(()=>sent.some(m=>m.action==="checkUpdate")),"update action from build tab");
  const collectLogs = page.locator('[data-action="collectLogs"]');
  await collectLogs.click();
  check(await page.evaluate(()=>sent.some(m=>m.action==="collectLogs" && !m.path && !m.password)),"collect logs from build tab");
  await page.locator("#build-tab").press("ArrowLeft");
  check(await page.locator("#settings-tab").getAttribute("aria-selected")==="true" &&
        await page.locator("#vision-form [name=password]").inputValue()==="test-test-test","settings lost on tab change");
  await page.locator("#vision-form [data-action=visionTest]").click();
  check(await page.evaluate(()=>sent.some(m=>m.action==="visionTest" && m.patch.api==="responses"&&m.password==="test-test-test" && m.patch.enabled)),"vision connection test");
  await page.evaluate(()=>window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name:"notice",payload:"插件消息"}})));
  check(await page.locator("[data-action=visionTest]").isDisabled(),"plugin interrupted test");
  await page.evaluate(()=>window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name:"visionChanged",payload:{Notice:"ok",RequestID:sent.findLast(x=>x.action==="visionTest").requestID}}})));
  check(!(await page.locator("[data-action=visionTest]").isDisabled()),"connection test did not finish");
  await page.locator("#vision-form [data-action=visionTest]").click();
  await page.locator("#vision-form [name=model]").fill("different");
  await page.evaluate(()=>window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name:"visionChanged",payload:{Notice:"obsolete",RequestID:sent.findLast(x=>x.action==="visionTest").requestID}}})));
  check(!(await page.locator("#vision-status").textContent()).includes("obsolete"),"old test result applied to a new configuration");
  await page.locator("#vision-form [type=submit]").click();
  check(await page.evaluate(()=>sent.some(m=>m.action==="visionSave" && m.patch.api==="responses"&&m.patch.paste==="sequence")),"vision config");
  await page.screenshot({path:"vision-settings.png"});
  await page.locator("#vision-settings summary").click();
  check(await page.locator("#density").inputValue()==="3","density default");
  await page.locator("#density").evaluate(e=>e.closest("details").open=true);
  await page.locator("#density").selectOption("2");
  check(await page.evaluate(()=>sent.some(m=>m.patch?.clipboard?.display?.textMaxLines===2)),"compact setting");
  await page.locator('[data-setting="shortcuts.openClipboard"]').evaluate(e=>e.closest("details").open=true);
  const cap=page.locator('[data-setting="shortcuts.openClipboard"] .shortcut-capture');
  await cap.click();
  await page.keyboard.press("Alt+Q");
  check(await page.evaluate(()=>sent.some(m=>m.action==="saveShortcut" && m.value==="Alt+Q")),"hotkey request");
  check(!(await cap.textContent()).includes("Q"),"premature hotkey confirmation");
  await page.evaluate(()=>window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name:"shortcutStatus",payload:{"shortcuts.openClipboard":{value:"Alt+C",error:"occupied"}}}})));
  check(await page.locator(".shortcut-error").first().textContent()==="occupied","registration status");
  for (const busy of [true,false]) {
    await page.evaluate(payload=>window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name:"transferBusy",payload}})),busy);
    check(await page.locator("#exportPath").isDisabled()===busy && await page.locator("#importPath").isDisabled()===busy,"transfer controls");
    check(await collectLogs.isDisabled()===busy,"log collection during transfer");
    if (busy) {
      await page.evaluate(()=>window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name:"transferStage",payload:{Action:"move",Stage:2}}})));
      check((await page.locator(".transfer-step").innerText()).includes("2 / 3 · 复制并校验数据"),"wrong migration stage");
    } else check(!await page.locator(".transfer-step").count(),"progress after completion");
  }
  await page.goto(new URL("/update",page.url()).href);
  check(await page.locator('[data-setting="update.autoCheck"]').isChecked() &&
        await page.locator('[data-setting="update.frequency"]').inputValue()==="daily","daily update defaults");
  check(!errors.length,"browser exceptions");
  return "history checks passed";
}
