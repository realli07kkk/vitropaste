async page => {
  page.setDefaultTimeout(5000);
  const errors=[];
  page.on("pageerror",e=>errors.push(e.message));
  page.on("console",m=>{if(m.text().includes("Content Security Policy"))errors.push(m.text());});
  const check=(ok,label)=>{if(!ok)throw new Error(label+" "+errors.join(" / "));};
  const send=(name,payload)=>page.evaluate(({name,payload})=>window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name,payload}})),{name,payload});
  const button=mark=>page.locator('[data-mark="'+mark+'"]');
  const canvas=page.locator("#markup .upper-canvas");
  const draw=async(x,y,x2,y2)=>{
    const r=await canvas.boundingBox();
    const at=(x,y,steps=1)=>page.mouse.move(r.x+r.width*x/240,r.y+r.height*y/120,{steps});
    await at(x,y);
    await page.mouse.down();
    if(x2!==undefined)await at(x2,y2,8);
    await page.mouse.up();
  };
  const writes=()=>page.evaluate(()=>sent.filter(m=>["paste","copy"].includes(m.action)).length);
  const row=page.locator(".record.selected[data-kind=image]");
  await page.addInitScript(()=>{
    window.sent=[];
    window.webkit={messageHandlers:{vitropaste:{postMessage:s=>sent.push(JSON.parse(s))}}};
  });
  await page.setViewportSize({width:966,height:595});
  await page.reload();
  await page.mouse.move(2,2);
  await row.waitFor();
  await send("visible",{openID:71});
  await page.waitForFunction(()=>!document.querySelector(".htmx-settling"));
  await row.focus();
  await page.keyboard.press("Space");
  const edit=page.locator(".markup-open");
  await edit.waitFor();
  const ai=page.locator('#preview [data-action="visionStart"]');
  check(await ai.innerText()==="AI 图片理解","expected image without description");
  // 同一张测试图也按预览宽度上限显示，覆盖原先 AI 容器固定 510px 造成的右侧错位。
  const picture=page.locator("#preview .preview-image");
  for (const [width,display] of [[966,240],[966,640],[360,640]]) {
    await page.setViewportSize({width,height:595});
    await picture.evaluate((img,w)=>{img.width=w;},display);
    const [left,right,preview]=await page.evaluate(()=>[
      ".markup-open",'#preview [data-action="visionStart"]',"#preview"
    ].map(selector=>document.querySelector(selector).getBoundingClientRect().toJSON()));
    check(Math.abs(left.y-right.y)<1 && Math.abs(left.height-right.height)<1 &&
      Math.abs(right.left-left.right-6)<1 && left.x>=preview.x && right.right<=preview.right && preview.right-right.right<=12,
      "preview buttons must share a row at "+width+"px "+JSON.stringify({left,right}));
  }
  await page.setViewportSize({width:966,height:595});
  await send("appearance",true);
  await page.locator("#preview").screenshot({path:"preview-actions.png",animations:"disabled"});
  await send("appearance",false);
  await picture.evaluate(img=>img.removeAttribute("width"));
  check(!await page.evaluate(()=>document.querySelector('script[src$="/markup.js"],canvas')),"eager image tools");
  const zoom=page.locator('#preview [data-action=loupe]');
  await zoom.click();
  const lens=page.locator("#preview .image-loupe");
  await lens.waitFor();
  await picture.hover();
  await page.waitForFunction(()=>document.querySelector(".image-loupe")?.width<=288);
  check(await lens.evaluate(c=>c.getBoundingClientRect().bottom<=document.querySelector("#preview .preview-image").getBoundingClientRect().bottom+1),"lens overlaps controls");
  check(await zoom.getAttribute("data-zoom")==="2×" && await lens.evaluate(c=>{
    const p=c.getContext("2d").getImageData(c.width/2,c.height/2,1,1).data;
    return Math.abs(p[0]-80)<3 && Math.abs(p[1]-110)<3 && p[2]===228;
  }),"loupe wrong sample");
  await page.screenshot({path:"loupe.png",animations:"disabled"});
  await picture.dblclick();
  check(await writes()===0,"loupe pasted");
  await zoom.click();
  check(await zoom.getAttribute("data-zoom")==="3×","loupe cycle");
  await zoom.press("Escape");
  check(!await lens.count() && await edit.isVisible(),"loupe cleanup");
  for (let i=0;i<8;i++) {
    await zoom.click();
    await zoom.click();
    await zoom.click();
  }
  check(!await page.locator("canvas").count() && await zoom.getAttribute("aria-pressed")==="false","loupe retained canvas");
  check(!await page.evaluate(()=>!!window.fabric),"loaded Fabric before editing");
  await edit.click();
  await canvas.waitFor();
  check(await page.evaluate(()=>fabric.version==="7.4.0"),"version");
  const reset=button("reset");
  check(await button("compare").isDisabled(),"compare enabled without changes");
  await button("loupe").click();
  await page.locator(".markup-stage .image-loupe").waitFor();
  check(await reset.isDisabled(),"reset enabled on original");
  await draw(20,20,100,78);
  await page.keyboard.press("Escape");
  check(!await page.locator(".image-loupe").count() && await canvas.isVisible(),"editor lens prevented drawing");
  check(await button("undo").isEnabled(),"rectangle");
  await page.locator('[data-ink=blue]').click();
  await page.locator('[data-size="2"]').click();
  await draw(60,48,67,52);
  check(await button("delete").isEnabled(),"lost selection on move");
  for(let i=0;i<3;i++) {
    await button("undo").click();
    await page.locator('[data-mark=redo]:enabled').waitFor();
  }
  await page.locator('[data-ink=red]').click();
  await page.locator('[data-size="1"]').click();
  await send("historyChanged");
  await page.waitForFunction(()=>!document.querySelector(".htmx-settling"));
  await button("text").click();
  await draw(28,34);
  await page.keyboard.insertText("需要调整");
  await page.keyboard.press("Enter");
  const textBox=await canvas.boundingBox();
  await page.mouse.dblclick(textBox.x+textBox.width*0.18,textBox.y+textBox.height*0.33);
  await page.waitForFunction(()=>document.activeElement.name==="fabricTextarea");
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText("这里需要修改");
  await page.keyboard.press("Enter");
  check(await writes()===0,"text Enter pasted");
  await button("arrow").click();
  await draw(148,60,104,42);
  await button("ellipse").click();
  await draw(211,90,160,60);
  await button("mosaic").click();
  await draw(144,18,203,42);
  await button("pen").click();
  await draw(40,99,135,93);
  await button("undo").click();
  await page.locator('[data-mark=redo]:enabled').waitFor();
  await page.keyboard.press("Control+Shift+z");
  await page.locator('[data-mark=copy]:enabled').waitFor();
  check(await button("redo").isDisabled(),"redo");
  await page.screenshot({path:"markup.png",animations:"disabled"});
  await button("compare").click();
  const split=page.locator(".compare-range");
  await page.screenshot({path:"compare.png",animations:"disabled"});
  await split.press("End");
  check(await page.locator(".compare-base").evaluate(c=>{
    const p=c.getContext("2d");
    const pixel=x=>p.getImageData(Math.floor(x*c.width/240),Math.floor(26*c.height/120),1,1).data.join();
    return pixel(153)===pixel(158) && pixel(153)!==pixel(165);
  }),"comparison exposed original mosaic");
  await split.press("Home");
  check(await split.inputValue()==="0" && await writes()===0,"comparison changed output");
  await split.press("Escape");
  check(!await split.count() && await canvas.isVisible(),"comparison escape");
  for (let i=0;i<4;i++) {
    await button("compare").click();
    await button("compare").click();
  }
  check(await page.locator("#markup canvas").count()===2 && !await split.count(),"comparison retained layers");
  // 六种标注整体还原。撤销后，下面的成品像素检查必须仍然能找到全部工具的结果。
  await reset.click();
  check(await reset.isDisabled() && await button("delete").isDisabled() && await canvas.isVisible() &&
    await writes()===0,"reset did not clear in place");
  await button("undo").click();
  await page.locator('[data-mark=reset]:enabled').waitFor();
  await button("redo").click();
  await page.locator('[data-mark=copy]:enabled').waitFor();
  check(await reset.isDisabled(),"redo did not restore original");
  await button("undo").click();
  await page.locator('[data-mark=reset]:enabled').waitFor();
  await send("appearance",true);
  await page.setViewportSize({width:420,height:390});
  await page.waitForFunction(()=>document.querySelector(".upper-canvas").clientWidth<420);
  await page.screenshot({path:"markup-narrow.png",animations:"disabled"});
  check(await page.locator(".markup-footer").evaluate(el=>el.scrollWidth<=el.clientWidth),"markup footer overflow");
  await button("compare").click();
  await page.setViewportSize({width:395,height:370});
  await page.waitForFunction(()=>document.querySelector(".compare-base").width===document.querySelector(".lower-canvas").width);
  check(await page.locator(".markup-options").evaluate(el=>el.scrollWidth<=el.clientWidth),"markup tools overflow");
  await button("copy").click();
  await page.waitForFunction(()=>sent.some(m=>m.action==="copy"));
  const id=await row.getAttribute("data-id");
  const checkOutput=async action=>page.evaluate(async({id,action})=>{
    const m=sent.findLast(m=>m.action===action);
    if(!m||m.id!==id||m.mode!=="annotated"||m.openID!==71||!m.requestID||m.markup.mosaics.length!==1)throw Error("wrong write");
    const data=await fetch("/fixture/markup",{method:"POST",body:JSON.stringify(m)});
    if(!data.ok)throw Error(await data.text());
    const bitmap=await createImageBitmap(await data.blob());
    if(bitmap.width!==240||bitmap.height!==120)throw Error("resized output");
    const ctx=document.createElement("canvas");
    ctx.width=240;ctx.height=120;
    const p=ctx.getContext("2d");
    p.drawImage(bitmap,0,0);
    const pixel=(x,y)=>p.getImageData(x,y,1,1).data.join();
    if(pixel(1,1)!=="20,169,228,255")throw Error("lost background");
    if(pixel(153,26)!==pixel(158,29)||pixel(153,26)===pixel(165,26))throw Error("mosaic");
    for(const [kind,rect] of Object.entries({rect:[18,24,5,34],text:[26,33,70,23],arrow:[109,40,35,25],ellipse:[156,58,61,34],pen:[40,88,96,15]})){
      const pixels=p.getImageData(...rect).data;
      if(!pixels.some((value,i)=>i%4===0&&value>150))throw Error("missing "+kind+" peak="+Math.max(...pixels.filter((_,i)=>i%4===0)));
    }
    return m.requestID;
  },{id,action});
  const first=await checkOutput("copy");
  await send("markupResult",{RequestID:"old",Success:true});
  check(await button("paste").isDisabled(),"stale response");
  await send("markupResult",{RequestID:first,Success:false});
  await page.keyboard.press("Enter");
  await page.waitForFunction(()=>sent.some(m=>m.action==="paste"));
  const last=await checkOutput("paste");
  await send("markupResult",{RequestID:last,Success:true});
  check(!await canvas.count() && await writes()===2,"editor lifecycle");
  await edit.click();
  await canvas.waitFor();
  await draw(10,20,80,60);
  await page.keyboard.press("Delete");
  check(!await button("delete").isEnabled(),"delete");
  await page.keyboard.press("Escape");
  check(await edit.isVisible() && !await canvas.count(),"escape");
  await edit.click();
  await canvas.waitFor();
  await button("text").click();
  await draw(18,28);
  await page.keyboard.insertText("未完成的标注");
  await send("hidden");
  check(!await canvas.count() && !await page.locator("#markup textarea").count() && await writes()===2,"hidden left draft");
  await send("visible",{openID:72});
  await row.focus();
  await page.keyboard.press("Space");
  await edit.click();
  await canvas.waitFor();
  await button("text").click();
  await draw(12,14);
  await page.keyboard.insertText("输入时直接还原");
  await reset.click();
  check(await reset.isDisabled() && !await page.locator("#markup textarea").count(),"text still editing after reset");
  await button("copy").click();
  await page.waitForFunction(()=>sent.some(m=>m.action==="copy" && m.openID===72));
  check(await page.evaluate(async()=>{
    const msg=sent.findLast(m=>m.action==="copy");
    const output=await fetch("/fixture/markup",{method:"POST",body:JSON.stringify(msg)});
    const source=await fetch(document.querySelector("#preview .preview-image").src);
    const a=new Uint8Array(await output.arrayBuffer()),b=new Uint8Array(await source.arrayBuffer());
    return output.ok && source.ok && a.length===b.length && a.every((v,i)=>v===b[i]);
  }),"reset copy changed original PNG");
  await send("hidden");

  // 从预览直接进入裁切。反向拉框、移动、拖角和边、逐像素微调，最后用数值指定大小。
  await page.setViewportSize({width:966,height:595});
  await send("visible",{openID:73});
  await send("appearance",false);
  await row.focus();
  await page.keyboard.press("Space");
  await page.locator("#preview [data-action=crop]").click();
  const crop=page.locator(".crop-surface");
  const width=page.locator("[name=crop-width]"), height=page.locator("[name=crop-height]");
  await crop.waitFor();
  await page.locator("#markup").evaluate(el=>Promise.all(el.getAnimations().map(a=>a.finished)));
  check(await width.inputValue()==="240" && await height.inputValue()==="120","crop initial size");
  await draw(196,96,36,16);
  check(await width.inputValue()==="160" && await height.inputValue()==="80","reverse crop");
  await draw(100,50,104,54);
  await draw(200,100,190,95);
  await draw(40,45,36,45);
  check(await width.inputValue()==="154" && await height.inputValue()==="75","crop edge handles");
  await page.keyboard.press("ArrowRight");
  await page.keyboard.press("ArrowDown");
  await page.screenshot({path:"crop.png",animations:"disabled"});
  await width.fill("0");
  await button("copy").click();
  check(await crop.isVisible() && await writes()===3,"invalid crop copied");
  await width.fill("100");
  await height.fill("60");
  await height.press("Enter");
  check(!await crop.count() && await writes()===3 && await reset.isEnabled() && await button("compare").isDisabled(),
    "apply crop must not publish or create an annotation");
  await button("undo").click();
  await page.locator('[data-mark=redo]:enabled').waitFor();
  check(await reset.isDisabled(),"undo crop");
  await button("redo").click();
  await page.locator('[data-mark=reset]:enabled').waitFor();
  await button("crop").click();
  await button("crop-full").click();
  check(await width.inputValue()==="240","full crop");
  await page.keyboard.press("Escape");
  check(!await crop.count() && await canvas.isVisible(),"escape crop closed the editor");
  await reset.click();
  check(await reset.isDisabled(),"crop not reset");
  await button("undo").click();
  await page.locator('[data-mark=reset]:enabled').waitFor();
  const checkCrop=async (action,left,top)=>{
    await page.waitForFunction(a=>sent.some(m=>m.openID===73 && m.action===a),action);
    return page.evaluate(async({action,left,top})=>{
      const m=sent.findLast(m=>m.action===action);
      const {crop,layer,original}=m.markup;
      const marked=action==="paste";
      if(original || !!layer!==marked || crop.min.x!==left || crop.min.y!==top ||
          crop.max.x!==left+100 || crop.max.y!==top+60)throw Error("wrong crop "+JSON.stringify(crop));
      const data=await fetch("/fixture/markup",{method:"POST",body:JSON.stringify(m)});
      if(!data.ok)throw Error(await data.text());
      const bitmap=await createImageBitmap(await data.blob());
      if(bitmap.width!==100 || bitmap.height!==60)throw Error("resampled crop");
      const p=document.createElement("canvas").getContext("2d");
      p.drawImage(bitmap,0,0);
      for (const [x,y] of [[0,0],[99,59]]) {
        const pixel=p.getImageData(x,y,1,1).data;
        if(pixel.join()!==[20+Math.floor((left+x)/2),170-top-y,228,255].join())throw Error("offset crop");
      }
      if(marked && !p.getImageData(15,20,3,6).data.some((v,i)=>i%4===0 && v>150))throw Error("shifted annotation");
      return m.requestID;
    },{action,left,top});
  };
  await button("copy").click();
  const copied=await checkCrop("copy",37,21);
  await send("markupResult",{RequestID:copied,Success:false});
  await button("crop").click();
  await width.fill("4");
  await height.fill("4");
  await draw(39,23,49,33);
  check(await page.locator(".crop-box").evaluate(el=>{
    const r=el.getBoundingClientRect(), full=el.parentElement.getBoundingClientRect();
    return Math.round((r.x-full.x)/full.width*240)===47 && Math.round((r.y-full.y)/full.height*120)===31;
  }) && await width.inputValue()==="4" && await height.inputValue()==="4","small crop can't move");
  await button("crop-cancel").click();
  // 在已裁切的画布上加标注，再移动选区，窄窗下直接粘贴。
  await button("rect").click();
  await draw(48,30,168,90);
  await button("compare").click();
  check(await page.locator(".compare-base").evaluate(c=>{
    const p=c.getContext("2d").getImageData(c.width/2,c.height/2,1,1).data;
    return Math.abs(p[0]-63)<=1 && Math.abs(p[1]-119)<=1 && p[2]===228;
  }),"comparison ignored crop");
  await button("loupe").click();
  await page.locator(".markup-stage .image-loupe").waitFor();
  await button("crop").click();
  check(!await page.locator(".image-loupe").count() && await width.inputValue()==="100","lost applied crop");
  await draw(80,48,84,50);
  await send("appearance",true);
  await page.setViewportSize({width:360,height:370});
  await page.waitForFunction(()=>document.querySelector(".crop-surface").clientWidth<360);
  await page.screenshot({path:"crop-narrow.png",animations:"disabled"});
  check(await page.locator(".crop-options,.markup-footer").evaluateAll(els=>els.every(el=>el.scrollWidth<=el.clientWidth)),
    "crop controls overflow");
  await button("paste").click();
  const pasted=await checkCrop("paste",41,23);
  await send("markupResult",{RequestID:pasted,Success:true});
  check(!await canvas.count() && !await crop.count(),"retained crop surface");
  await edit.click();
  await canvas.waitFor();
  await button("crop").click();
  check(await width.inputValue()==="240" && await height.inputValue()==="120","retained crop selection");
  await send("hidden");
  check(!await crop.count() && !await page.locator("#markup.cropping").count() && await writes()===5,"hidden left crop draft");
  check(!errors.length,"browser exceptions");
  return "markup checks passed";
}
