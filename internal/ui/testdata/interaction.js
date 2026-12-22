async page => {
  page.setDefaultTimeout(4500);
  const errors=[];
  page.on("pageerror",e=>errors.push(e.message));
  const check=(ok,label)=>{if(!ok)throw new Error(label+" "+errors.join(" / "));};
  const send=(name,payload)=>page.evaluate(({name,payload})=>window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name,payload}})),{name,payload});
  const row=i=>page.locator('.record[data-index="'+i+'"]');
  const q=page.locator("input[name=q]");
  const pastes=()=>page.evaluate(()=>sent.filter(m=>m.action==="paste").map(m=>m.id));
  async function stall(fragment) {
    let release;
    const gate=new Promise(resolve=>{release=resolve;});
    await page.route("**/fragments/"+fragment+"?*",async route=>{await gate;await route.continue();},{times:1});
    return {release,waiting:page.waitForRequest(r=>r.url().includes("fragments/"+fragment+"?"))};
  }
  await page.addInitScript(()=>{
    window.sent=[];
    window.webkit={messageHandlers:{vitropaste:{postMessage:s=>sent.push(JSON.parse(s))}}};
  });
  await page.setViewportSize({width:966,height:595});
  await page.goto(new URL("/",page.url()).href);
  await page.mouse.move(2,2);
  await page.waitForFunction(()=>document.querySelector(".record.selected")&&!document.querySelector(".htmx-settling"));
  const copy=row(0).locator('[data-action=copy][data-plain=false]');
  const width=await copy.evaluate(el=>el.offsetWidth);
  await copy.click();
  const token=await page.evaluate(()=>sent.findLast(m=>m.action==="copy")?.requestID);
  check(token && !await page.locator(".copy-confirmed").count(),"copy before native response");
  await send("historyChanged","obsolete");
  await page.waitForFunction(()=>!document.querySelector(".htmx-request"));
  check(!await page.locator(".copy-confirmed").count(),"accepted stale copy");
  await send("historyChanged",token);
  await page.locator(".copy-confirmed").waitFor();
  check(await copy.evaluate(el=>el.offsetWidth)===width,"copy changed button width");
  await page.locator(".copy-confirmed").waitFor({state:"detached"});
  await page.emulateMedia({reducedMotion:"no-preference"});
  for(const action of ["favorite","pin"]){
    const field=action==="pin"?"pinned":"favorite";
    for(const value of ["true","false"]){
      const trigger=row(0).locator('[data-action="'+action+'"]');
      const previous=await page.evaluate(()=>sent.length);
      await trigger.click();
      await page.evaluate(async({action,value,previous})=>{
        const m=sent.slice(previous).find(m=>m.action===action);
        if(m?.value!==value)throw Error("unexpected "+action+" "+value+" scroll="+document.querySelector("#scroll").scrollTop);
        const res=await fetch("/fixture/flag",{method:"POST",body:JSON.stringify(m)});
        if(!res.ok)throw Error(action+" "+res.status+" "+await res.text()+" "+JSON.stringify(m));
      },{action,value,previous});
      await send("historyChanged");
      await page.locator('.record.selected[data-'+field+'="'+value+'"] .action-changed[data-action="'+action+'"]').waitFor();
      const offset=await page.locator("#scroll").evaluate(s=>s.scrollTop);
      check(offset===0,"first row moved after "+action+"="+value+" offset="+offset);
    }
  }
  await row(0).locator(".vision-button").click();
  await page.locator("#preview .vision-text").waitFor();
  const preview=await stall("preview");
  await send("historyChanged");
  await preview.waiting;
  await page.locator("[data-action=visionEditOpen]").click();
  const input=page.locator(".vision-editor textarea");
  await input.fill("中".repeat(23000));
  await page.locator("[data-action=visionEdit]").click();
  check(await input.isVisible() && (await input.inputValue()).length===23000 && !await page.evaluate(()=>sent.some(m=>m.action==="visionEdit")),"oversized draft was sent or discarded");
  await input.fill("编辑中的文字");
  preview.release();
  await page.waitForTimeout(180);
  check(await input.isVisible()&&await input.inputValue()==="编辑中的文字","refresh destroyed draft");
  await page.locator("[data-action=visionEdit]").click();
  const request=await page.evaluate(()=>sent.findLast(m=>m.action==="visionEdit"));
  await send("visionEditResult",{RequestID:request.requestID,Notice:"保存失败"});
  check(await input.isVisible()&&await input.inputValue()==="编辑中的文字","failure destroyed draft");
  await page.locator("[data-action=visionEditCancel]").click();
  // 再点同一条记录也能关掉预览，迟到的后台刷新不能重新打开它。
  const delayed=await stall("preview");
  await send("historyChanged");
  await delayed.waiting;
  await row(0).click({position:{x:55,y:22}});
  delayed.release();
  await page.waitForFunction(()=>!document.querySelector(".htmx-settling,.htmx-request"));
  check(!await page.locator("#preview").isVisible() && !(await pastes()).length,"list click failed to dismiss preview");
  await page.mouse.move(2,2);
  await q.focus();
  for(let i=0;i<5;i++)await page.keyboard.press("ArrowDown");
  await page.locator("#selection-status").filter({hasText:"synthetic visibility test"}).waitFor({state:"attached"});
  const promoted=page.locator('.record[data-id="'+await row(5).getAttribute("data-id")+'"]');
  check(await page.evaluate(async()=> (await fetch("/fixture/mask",{method:"POST"})).ok),"mask fixture");
  await send("historyChanged");
  await promoted.filter({hasText:"敏感内容已遮盖"}).waitFor();
  check(!(await page.locator("#preview").textContent()).includes("synthetic visibility test") &&
    !(await page.locator("#selection-status").textContent()).includes("synthetic visibility test"),"stale sensitive content");
  if(await page.locator("#preview").isVisible())await page.keyboard.press("Escape");
  await page.waitForFunction(()=>!document.querySelector(".htmx-settling"));
  await promoted.focus();
  await page.keyboard.press("Space");
  await page.locator("#reveal").hover();
  await page.mouse.down();
  await page.locator("#preview .rich").first().filter({hasText:"synthetic visibility test"}).waitFor();
  await page.mouse.up();
  check(!(await page.locator("#preview").textContent()).includes("synthetic visibility test"),"release left text visible");
  await page.keyboard.press("Escape");
  const list=await stall("list");
  await q.fill("record 0088");
  await list.waiting;
  await row(4).dblclick({position:{x:60,y:20}});
  check(!(await pastes()).length,"pasted previous results");
  list.release();
  await row(0).filter({hasText:"0088"}).waitFor();
  const next=await stall("list");
  await q.fill("record 0089");await q.press("Enter");
  await next.waiting;
  await send("historyChanged");next.release();
  await page.waitForFunction(()=>sent.some(m=>m.action==="paste"));
  check(JSON.stringify(await pastes())===JSON.stringify([await row(0).getAttribute("data-id")]),"queued Enter");
  await q.focus();await send("hidden");await send("visible");
  await row(1).waitFor();
  await page.waitForFunction(()=>!document.querySelector(".htmx-settling"));
  check(await page.evaluate(()=>document.activeElement.name!=="q"),"stale search focus");
  await page.keyboard.press("Space");await page.locator("#preview:visible").waitFor();
  await page.keyboard.press("Escape");
  // 同一条截图和文件被重新标为敏感时，也要立即清空预览及编辑器。
  for (const kind of ["image","files"]) {
    if (kind==="files") {
      await send("hidden");
      await page.locator("#panel").evaluate(el=>el.dataset.category="files");
      await send("visible");
      await page.locator('.range[data-total="3"] .record.selected[data-kind=files]').waitFor();
    } else {
      await page.keyboard.press("ArrowDown");
    }
    const active=page.locator(".record.selected[data-kind="+kind+"]");
    const id=await active.getAttribute("data-id");
    await page.waitForFunction(()=>!document.querySelector(".htmx-settling"));
    await page.keyboard.press("Space");
    await page.locator("#preview .preview-image").first().waitFor();
    if (kind==="image") {
      await page.locator("[data-action=visionEditOpen]").click();
      await input.fill("敏感草稿");
    } else check(!await page.locator(".markup-open,[data-action=crop]").count(),"offered image editing for a file");
    check(await page.evaluate(async id=>(await fetch("/fixture/mask?id="+id,{method:"POST"})).ok,id),"promote "+kind);
    await send("historyChanged");
    await page.locator('.record[data-id="'+id+'"][data-masked=true]').waitFor();
    check(!await page.locator("#preview img,#preview textarea,.markup-open,.picture-tool,.image-loupe").count(),"revealed "+kind);
  }
  await send("navigation","focusSearch");
  check(await page.evaluate(()=>document.activeElement.name==="q"),"native search navigation");
  check(await page.evaluate(async()=> (await fetch("/fixture/narrow",{method:"POST"})).ok),"narrow fixture");
  await page.setViewportSize({width:420,height:390});
  await page.reload();
  await page.locator('.range[data-total="1"] .semantic-row').waitFor();
  await row(0).hover();
  check(await row(0).evaluate(el=>{
    const menu=el.querySelector('[data-action="menu"]').getBoundingClientRect();
    return menu.width>0 && menu.right<=el.getBoundingClientRect().right && el.querySelector(".meta-main").clientWidth>=90;
  }),"narrow menu clipped");
  check(!errors.length,"browser exceptions");
  return "interaction checks passed";
}
