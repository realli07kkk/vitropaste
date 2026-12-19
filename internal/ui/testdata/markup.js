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
  check(!errors.length,"browser exceptions");
  return "markup checks passed";
}
