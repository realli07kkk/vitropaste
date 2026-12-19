// 使用与交互测试相同的临时库和窗口。帧等待包含显示器节拍，单独报告主线程时间。
async page => {
  await page.setViewportSize({width:966,height:595});
  const cdp=await page.context().newCDPSession(page);
  await cdp.send("Performance.enable");
  const metrics=async()=>Object.fromEntries((await cdp.send("Performance.getMetrics")).metrics.map(m=>[m.name,m.value]));
  const med=a=>a.sort((x,y)=>x-y)[Math.floor(a.length/2)];
  const requests=[];
  page.on("request",r=>requests.push(r.url()));
  await page.addInitScript(()=>{
    let done,seq=0;
    window.webkit={messageHandlers:{vitropaste:{postMessage:s=>{
      if(JSON.parse(s).action==="frameReady"&&done)done();
    }}}};
    window.openPanel=()=>new Promise(resolve=>{
      done=resolve;
      window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name:"hidden"}}));
      window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name:"visible",payload:{openID:++seq}}}));
    });
  });
  const first=[];
  for(let i=0;i<10;i++){
    await page.reload();
    const ms=await page.evaluate(async()=>{
      while(!document.querySelector(".record.selected")) await new Promise(r=>requestAnimationFrame(r));
      return performance.now();
    });
    if(i)first.push(ms);
  }
  await page.waitForFunction(()=>!document.querySelector(".htmx-settling"));
  await page.evaluate(()=>openPanel());
  const stats={firstRowMs:+med(first).toFixed(2)};
  for(const task of ["reopen","scroll","navigate","pointer","refresh"]){
    const samples=[];
    for(let round=0;round<6;round++){
      const before=await metrics(),start=requests.length;
      const elapsed=await page.evaluate(async task=>{
        const scroll=document.getElementById("scroll");
        const frame=()=>new Promise(r=>requestAnimationFrame(r));
        const begin=performance.now();
        if(task==="refresh"){
          for(let i=0;i<8;i++){
            const settled=new Promise(resolve=>document.addEventListener("htmx:afterRequest",resolve,{once:true}));
            window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name:"historyChanged"}}));
            await settled;
          }
        }else if(task==="reopen"){
          for(let i=0;i<20;i++)await openPanel();
        }else{
          const item=document.querySelector(".record.selected");
          for(let i=0;i<40;i++){
            if(task==="scroll")scroll.scrollTop=Math.min(i+1,39-i)*78;
            else if(task==="pointer")item.dispatchEvent(new PointerEvent("pointermove",{bubbles:true,pointerType:"mouse",clientX:80+i*12,clientY:80+i}));
            else window.dispatchEvent(new CustomEvent("vitropaste",{detail:{name:"navigation",payload:i%8<4?"ArrowDown":"ArrowUp"}}));
            await frame();
          }
          if(task==="pointer"){
            if(!item.classList.contains("reflecting"))throw Error("inactive pointer path");
            scroll.dispatchEvent(new PointerEvent("pointerleave"));
          }
        }
        await frame();
        return performance.now()-begin;
      },task);
      const after=await metrics();
      const delta=k=>after[k]-before[k];
      if(round)samples.push({wall:elapsed,task:delta("TaskDuration")*1000,layouts:delta("LayoutCount"),lists:requests.slice(start).filter(x=>x.includes("/fragments/list")).length});
    }
    stats[task]=Object.fromEntries(Object.keys(samples[0]).map(k=>[k,+med(samples.map(r=>r[k])).toFixed(2)]));
  }
  await page.waitForTimeout(300);
  const idle=await metrics(),start=requests.length;
  await page.waitForTimeout(1000);
  const end=await metrics();
  stats.idle={layouts:end.LayoutCount-idle.LayoutCount,requests:requests.length-start,...await page.evaluate(()=>({
    rows:document.querySelectorAll(".record").length,animations:document.getAnimations().length,canvases:document.querySelectorAll("canvas").length
  }))};
  await cdp.detach();
  if(stats.idle.animations||stats.idle.requests||stats.idle.canvases||stats.idle.layouts||stats.idle.rows!==30||stats.reopen.lists||stats.scroll.lists||stats.refresh.lists!==8)throw Error(JSON.stringify(stats));
  return stats;
}
