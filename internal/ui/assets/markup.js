// 只在启用期间保留小画布。预览取已解码图片，标注取当前合成画布，避免穿透马赛克。
class ImageLoupe {
  static cycle(current, button, image, host) {
    if (current?.button === button && current.zoom === 2) {
      current.setZoom(3);
      return current;
    }
    current?.close();
    return current?.button === button ? null : new ImageLoupe(button,image,host);
  }

  constructor(button,image,host) {
    this.button = button;
    this.label = button.title;
    this.image = image;
    this.host = host;
    this.editing = image instanceof HTMLCanvasElement;
    this.x = this.y = .5;
    const lens = this.lens = document.createElement("canvas");
    lens.className = "image-loupe";
    lens.setAttribute("aria-hidden","true");
    host.append(lens);
    this.events = new AbortController();
    const options = {passive:true,signal:this.events.signal};
    const move = e => {
      this.pointer = {x:e.clientX,y:e.clientY};
      this.schedule();
    };
    const surface = this.editing ? host : image;
    surface.addEventListener("pointermove",move,options);
    surface.addEventListener("pointerdown",move,options);
    if (!this.editing) image.addEventListener("load",()=>this.schedule(),options);
    this.observer = new ResizeObserver(()=>this.schedule());
    this.observer.observe(image);
    this.setZoom(2);
  }
  setZoom(zoom) {
    this.zoom = zoom;
    this.button.dataset.zoom = zoom+"×";
    this.button.title = (en?"Magnifier ":"放大镜 ")+zoom+"×"+(zoom===2?(en?" · Next 3×":" · 下一档 3×"):(en?" · Turn off":" · 点击关闭"));
    this.button.setAttribute("aria-label",this.button.title);
    this.button.setAttribute("aria-pressed","true");
    this.schedule();
  }
  key(key) {
    if (document.activeElement !== this.button || !key.startsWith("Arrow")) return false;
    this.pointer = null;
    this.x += ({ArrowLeft:-1,ArrowRight:1}[key]||0)*.04;
    this.y += ({ArrowUp:-1,ArrowDown:1}[key]||0)*.04;
    this.schedule();
    return true;
  }
  schedule() {
    if (this.frame) return;
    this.frame = requestAnimationFrame(()=>{
      this.frame = 0;
      this.draw();
    });
  }
  draw() {
    const {image,host,lens,zoom,pointer} = this;
    const w = image.naturalWidth ?? image.width, h = image.naturalHeight ?? image.height;
    if (!w || !h || !image.isConnected) return;
    const r = image.getBoundingClientRect(), box = host.getBoundingClientRect();
    if (!r.width || !r.height) return;
    const clamp = (n,max=1)=>Math.min(max,Math.max(0,n));
    this.x = clamp(pointer ? (pointer.x-r.left)/r.width : this.x);
    this.y = clamp(pointer ? (pointer.y-r.top)/r.height : this.y);
    this.pointer = null;
    const size = Math.floor(Math.min(144,host.clientWidth,host.clientHeight,this.editing?144:r.height,r.width));
    const pixels = Math.ceil(size*Math.min(2,devicePixelRatio));
    if (!pixels) return;
    if (lens.width!==pixels || lens.height!==pixels) {
      lens.width = lens.height = pixels;
      lens.style.width = lens.style.height = size+"px";
    }
    const left = this.x*r.width+r.left-box.left-host.clientLeft;
    const top = this.y*r.height+r.top-box.top-host.clientTop;
    const offset = this.editing ? (left > box.width/2 ? -size-16 : 16) : -size/2;
    const x = clamp(left+offset,host.clientWidth-size)+host.scrollLeft;
    const y = (this.editing ? clamp(top-size/2,host.clientHeight-size) :
      r.top-box.top-host.clientTop+clamp(this.y*r.height-size/2,r.height-size))+host.scrollTop;
    lens.style.transform = "translate("+x+"px,"+y+"px)";
    const ctx = lens.getContext("2d");
    const sw = w*size/r.width/zoom, sh = h*size/r.height/zoom;
    ctx.clearRect(0,0,pixels,pixels);
    ctx.drawImage(image,this.x*w-sw/2,this.y*h-sh/2,sw,sh,0,0,pixels,pixels);
  }
  close() {
    this.events.abort();
    this.observer.disconnect();
    if (this.frame) cancelAnimationFrame(this.frame);
    this.lens.remove();
    this.lens.width = this.lens.height = 0;
    delete this.button.dataset.zoom;
    this.button.title = this.label;
    this.button.setAttribute("aria-label",this.label);
    this.button.setAttribute("aria-pressed","false");
  }
}

// 只在首次进入标注时加载本地 Fabric.js，不延长剪贴板首帧的等待时间。
let fabricReady;
function loadFabric() {
  return fabricReady ??= new Promise((resolve, reject) => {
    const script = document.createElement("script");
    script.src = "/assets/fabric.min.js";
    script.onload = resolve;
    script.onerror = () => { script.remove(); fabricReady = null; reject(new Error("Fabric.js")); };
    document.head.append(script);
  });
}

// 裁切框临时覆盖在画布上，始终用原图的整数像素记位置，不进入 Fabric 对象列表。
class CropSelection {
  constructor({dialog,stage,canvas,width,height,crop}) {
    this.dialog = dialog;
    this.full = {left:0,top:0,width,height};
    this.w = dialog.querySelector("[name=crop-width]");
    this.h = dialog.querySelector("[name=crop-height]");
    this.w.max = width;
    this.h.max = height;
    this.events = new AbortController();
    const options = {signal:this.events.signal};
    for (const input of [this.w,this.h]) {
      input.addEventListener("input",()=>{
        if (this.w.validity.valid && this.h.validity.valid) {
          this.set({...this.rect,width:this.w.valueAsNumber,height:this.h.valueAsNumber},false);
        }
      },options);
    }
    const surface = this.surface = document.createElement("div");
    surface.className = "crop-surface";
    const box = this.box = document.createElement("div");
    box.className = "crop-box";
    for (const edge of ["n","s","e","w","nw","ne","sw","se"]) {
      const handle = document.createElement("i");
      handle.dataset.edge = edge;
      box.append(handle);
    }
    surface.append(box);
    canvas.getContext().canvas.parentElement.append(surface);
    dialog.classList.add("cropping");
    this.set(crop || this.full);
    surface.addEventListener("pointerdown",e=>{
      if (e.button !== 0 || this.drag) return;
      e.preventDefault();
      stage.focus({preventScroll:true});
      const edge = e.target.dataset.edge || (e.target === box && !this.isFull() ? "move" : "new");
      this.drag = {id:e.pointerId,edge,start:this.point(e),rect:this.rect};
      surface.setPointerCapture(e.pointerId);
    });
    surface.addEventListener("pointermove",e=>this.dragTo(e));
    surface.addEventListener("pointerup",e=>{
      if (this.drag?.id !== e.pointerId) return;
      this.dragTo(e);
      this.drag = null;
    });
    surface.addEventListener("lostpointercapture",e=>{
      if (this.drag?.id !== e.pointerId) return;
      this.set(this.drag.rect);
      this.drag = null;
    });
  }

  isFull() { return this.rect.width === this.full.width && this.rect.height === this.full.height; }

  valid() { return !this.drag && this.w.reportValidity() && this.h.reportValidity(); }

  set({left,top,width,height},sync=true) {
    left = Math.max(0,Math.min(this.full.width-width,left));
    top = Math.max(0,Math.min(this.full.height-height,top));
    this.rect = {left,top,width,height};
    if (sync) {
      this.w.value = width;
      this.h.value = height;
    }
    const x = n => n/this.full.width*100+"%", y = n => n/this.full.height*100+"%";
    Object.assign(this.box.style,{left:x(left),top:y(top),width:x(width),height:y(height),
      cursor:this.isFull() ? "crosshair" : "move"});
  }

  point(e) {
    const r = this.surface.getBoundingClientRect();
    return {x:Math.round((e.clientX-r.left)*this.full.width/r.width),
      y:Math.round((e.clientY-r.top)*this.full.height/r.height)};
  }

  dragTo(e) {
    if (this.drag?.id !== e.pointerId) return;
    const {edge,start,rect} = this.drag;
    const {x,y} = this.point(e);
    const dx = x-start.x, dy = y-start.y;
    let {left,top,width,height} = rect;
    if (edge === "move") return this.set({...rect,left:left+dx,top:top+dy});
    let right = left+width, bottom = top+height;
    if (edge === "new") {
      left = Math.max(0,Math.min(start.x,x));
      top = Math.max(0,Math.min(start.y,y));
      right = Math.min(this.full.width,Math.max(start.x,x));
      bottom = Math.min(this.full.height,Math.max(start.y,y));
      if (right <= left || bottom <= top) return this.set(rect);
    } else {
      if (edge.includes("w")) left = Math.max(0,Math.min(right-1,left+dx));
      if (edge.includes("n")) top = Math.max(0,Math.min(bottom-1,top+dy));
      if (edge.includes("e")) right = Math.min(this.full.width,Math.max(left+1,right+dx));
      if (edge.includes("s")) bottom = Math.min(this.full.height,Math.max(top+1,bottom+dy));
    }
    this.set({left,top,width:right-left,height:bottom-top});
  }

  close() {
    this.events.abort();
    this.surface.remove();
    this.dialog.classList.remove("cropping");
  }
}

class MarkupEditor {
  constructor(dialog, image, id, source, onClose) {
    this.dialog = dialog;
    this.stage = dialog.querySelector(".markup-stage");
    this.hint = dialog.querySelector(".markup-hint");
    this.image = image;
    this.id = id;
    this.source = source;
    this.onClose = onClose;
    this.events = new AbortController();
    this.crop = null;
    this.history = [];
    this.index = -1;
    this.ink = "red";
    this.size = 1;
    this.tool = "rect";
    this.busy = true;
  }

  async open(cropFirst=false) {
    const {dialog, events, image} = this;
    const signal = events.signal;
    dialog.append($("#notice"));
    dialog.addEventListener("cancel", e => { e.preventDefault(); this.key("Escape"); }, {signal});
    dialog.addEventListener("click", e => {
      const b = e.target.closest("button");
      if (!b || b.closest("#notice")) return;
      const {mark, ink, size} = b.dataset;
      if (mark === "cancel") return this.key("Escape");
      if (this.busy) return;
      if (this.cropping) {
        if (mark === "crop-full") {
          this.cropping.set(this.cropping.full);
          this.stage.focus({preventScroll:true});
          return;
        }
        if (mark === "crop-cancel") return this.finishCrop(false);
        if (!["crop-apply","copy","paste"].includes(mark) || !this.finishCrop(true)) return;
        if (mark === "crop-apply") return;
      }
      this.finishText();
      if (this.compare) {
        this.stopCompare();
        if (mark === "compare") return;
      }
      if (mark === "crop") return this.startCrop();
      if (mark === "compare") return this.startCompare(b);
      if (mark === "loupe") {
        this.loupe = ImageLoupe.cycle(this.loupe,b,this.canvas.getContext().canvas,this.stage);
        b.focus({preventScroll:true});
        return;
      }
      if (mark === "copy" || mark === "paste") return this.submit(mark);
      if (ink || size !== undefined) this.restyle(ink, size);
      else if (mark === "undo" || mark === "redo") this.restore(mark === "undo" ? -1 : 1);
      else if (mark === "delete") this.remove();
      else if (mark === "reset") {
        // 清空裁切和标注只记一步，撤销时整组恢复。
        this.canvas.clear();
        if (this.crop) {
          this.setCrop(null);
          this.choose(this.tool);
        }
        this.remember();
      } else this.choose(mark);
      this.stage.focus({preventScroll:true});
    }, {signal});
    document.addEventListener("keydown", e => {
      if (e.isComposing || e.keyCode === 229 || e.altKey) return;
      const key = e.key;
      if (key === "Enter" && (e.shiftKey || e.target.closest("button"))) return;
      if (e.metaKey || e.ctrlKey) {
        if (this.cropping || this.active()?.isEditing || !["z","y"].includes(key.toLowerCase())) return;
        e.preventDefault();
        this.stopCompare();
        if (!this.busy) this.restore(e.shiftKey || key.toLowerCase() === "y" ? 1 : -1);
      } else if (this.key(key, e.repeat)) {
        e.preventDefault();
        e.stopPropagation();
      }
    }, {capture:true, signal});
    dialog.showModal();
    this.stage.focus({preventScroll:true});
    this.update();
    try {
      await Promise.all([loadFabric(), image.decode()]);
      if (signal.aborted) return;
      this.width = image.naturalWidth;
      this.height = image.naturalHeight;
      if (Math.max(this.width,this.height) > 16384 || this.width * this.height > 32 * 1024 * 1024) {
        this.close();
        toast(en ? "Image too large to edit" : "图片过大，暂时无法编辑");
        return;
      }
      const el = document.createElement("canvas");
      this.stage.append(el);
      const c = this.canvas = new fabric.Canvas(el, {
        selection:false, selectionKey:null, preserveObjectStacking:true, uniformScaling:false,
        fireRightClick:false, fireMiddleClick:false
      });
      this.resize();
      this.observer = new ResizeObserver(() => this.resize());
      this.observer.observe(this.stage);
      c.on("before:render", ({ctx}) => { if (ctx === c.getContext()) this.backdrop(ctx); });
      c.on("after:render", ({ctx}) => { if (this.loupe && ctx === c.getContext()) this.loupe.schedule(); });
      c.on("mouse:down", event => this.start(event));
      c.on("mouse:move", event => this.move(event));
      c.on("mouse:up", event => this.end(event));
      c.on("path:created", ({path}) => {
        this.configure(path, "pen");
        this.remember();
      });
      c.on("object:modified", () => this.remember());
      c.on("text:editing:entered", () => this.update());
      c.on("text:editing:exited", ({target}) => {
        if (!target.text.trim()) c.remove(target);
        this.remember();
      });
      for (const name of ["selection:created","selection:updated","selection:cleared"]) {
        c.on(name, () => this.update());
      }
      this.busy = false;
      this.remember();
      this.choose("rect");
      if (cropFirst) this.startCrop();
      this.stage.focus({preventScroll:true});
    } catch {
      if (signal.aborted) return;
      this.close();
      toast(en ? "Unable to open the image editor" : "暂时无法打开图片编辑器");
    }
  }

  close() {
    if (this.events.signal.aborted) return;
    this.events.abort();
    this.observer?.disconnect();
    this.stopCompare();
    this.stopLoupe();
    this.cropping?.close();
    if (this.canvas) {
      this.canvas.off();
      this.canvas.discardActiveObject();
      this.canvas.dispose();
    }
    this.stage.replaceChildren();
    this.dialog.close();
    document.body.append($("#notice"));
    this.onClose();
    send({action:"editEnd"});
  }

  get frame() {
    if (this.crop && !this.cropping) return this.crop;
    return {left:0,top:0,width:this.width,height:this.height};
  }

  resize() {
    const {left,top,width,height} = this.frame;
    const scale = Math.min(this.stage.clientWidth / width, this.stage.clientHeight / height);
    if (!scale) return;
    const w = Math.ceil(width*scale), h = Math.ceil(height*scale);
    if (this.canvas.width !== w || this.canvas.height !== h) this.canvas.setDimensions({width:w,height:h});
    this.canvas.setViewportTransform([scale,0,0,scale,-left*scale,-top*scale]);
    // 画布需向上取整，裁切框仍要对准实际图片边界，尤其是长截图。
    if (this.cropping) {
      this.cropping.surface.style.width = width*scale+"px";
      this.cropping.surface.style.height = height*scale+"px";
    }
    // 线宽、字号按首次显示大小换算为原图像素，调整窗口后不改变已画内容。
    // 小图放大预览时也要保证普通描边在最终 PNG 中超过一个像素。
    this.unit ??= Math.max(0.5, 1 / scale);
    if (this.compare) this.drawComparison();
  }

  setCrop(crop) {
    // 裁小大图后按新视口为后续标注计算线宽和字号，已有标注仍保留原尺寸。
    if (this.crop?.width !== crop?.width || this.crop?.height !== crop?.height) this.unit = null;
    this.crop = crop;
    this.resize();
  }

  startCrop() {
    this.stopLoupe();
    this.canvas.discardActiveObject();
    this.cropping = new CropSelection(this);
    this.resize();
    this.update();
    this.stage.focus({preventScroll:true});
  }

  finishCrop(apply) {
    const draft = this.cropping;
    if (apply && !draft.valid()) return false;
    draft.close();
    this.cropping = null;
    this.setCrop(apply ? (draft.isFull() ? null : draft.rect) : this.crop);
    if (apply) {
      this.choose("select");
      this.remember();
    } else this.update();
    this.stage.focus({preventScroll:true});
    return true;
  }

  stopLoupe() {
    this.loupe?.close();
    this.loupe = null;
  }

  // 对照时锁住编辑，左侧复用含马赛克的底图。拖动只改变裁剪，不重绘或导出整张原图。
  startCompare(button) {
    this.stopLoupe();
    this.canvas.discardActiveObject();
    this.canvas.requestRenderAll();
    const host = this.canvas.getContext().canvas.parentElement;
    const layer = document.createElement("canvas");
    const handle = document.createElement("span");
    const slider = document.createElement("input");
    layer.className = "compare-base";
    handle.className = "compare-line";
    slider.className = "compare-range";
    slider.type = "range";
    slider.value = "50";
    slider.setAttribute("aria-label",en?"Before on left, annotated on right. Pixelation retained.":"左侧标注前，右侧标注后，两侧保留马赛克");
    const move = () => {
      host.style.setProperty("--split",slider.value+"%");
      slider.setAttribute("aria-valuetext",slider.value+"%");
    };
    slider.addEventListener("input",move);
    this.compare = {button,host,layer,handle,slider};
    move();
    host.classList.add("comparing");
    host.append(layer,handle,slider);
    this.drawComparison();
    this.update();
    slider.focus({preventScroll:true});
  }
  drawComparison() {
    const {layer} = this.compare;
    const canvas = this.canvas.getContext().canvas;
    layer.width = canvas.width;
    layer.height = canvas.height;
    const ctx = layer.getContext("2d");
    const scale = canvas.width/this.canvas.width;
    ctx.scale(scale,scale);
    this.backdrop(ctx);
  }
  stopCompare() {
    if (!this.compare) return;
    const {host,layer,slider,handle,button} = this.compare;
    this.compare = null;
    host.classList.remove("comparing");
    host.style.removeProperty("--split");
    slider.remove();
    handle.remove();
    layer.remove();
    layer.width = layer.height = 0;
    if (this.events.signal.aborted) return;
    this.update();
    button.focus({preventScroll:true});
  }

  active() { return this.canvas?.getActiveObject(); }
  color() {
    const button = this.dialog.querySelector('[data-ink="' + this.ink + '"]');
    return getComputedStyle(button).getPropertyValue("--mark-color").trim();
  }
  stroke() { return [1.5,3,6][this.size] * this.unit; }
  fontSize() { return [16,23,34][this.size] * this.unit; }

  // 原图只在预览画布绘制，导出的独立画布保持透明。马赛克由 Go 对原图执行。
  backdrop(ctx) {
    const c = this.canvas;
    ctx.save();
    ctx.transform(...c.viewportTransform);
    const {left,top,width,height} = this.frame;
    ctx.beginPath();
    ctx.rect(left,top,width,height);
    ctx.clip();
    ctx.drawImage(this.image,left,top,width,height,left,top,width,height);
    const boxes = this.mosaics();
    if (boxes.length) {
      const step = Math.max(8,Math.ceil(Math.max(this.width,this.height)/100));
      if (!this.tiles) {
        const small = this.tiles = document.createElement("canvas");
        small.width = Math.ceil(this.width/step);
        small.height = Math.ceil(this.height/step);
        const p = small.getContext("2d");
        p.imageSmoothingEnabled = false;
        // 最后一列和最后一行可能不足整块，单独缩小，避免边缘变透明。
        const slices = length => {
          const whole = length-length%step;
          return [[0,whole],[whole,length-whole]].filter(([,size]) => size);
        };
        for (const [x,w] of slices(this.width)) {
          for (const [y,h] of slices(this.height)) {
            p.drawImage(this.image,x,y,w,h,x/step,y/step,Math.ceil(w/step),Math.ceil(h/step));
          }
        }
      }
      ctx.beginPath();
      for (const {min,max} of boxes) ctx.rect(min.x,min.y,max.x-min.x,max.y-min.y);
      ctx.clip();
      ctx.clearRect(0,0,this.width,this.height);
      ctx.imageSmoothingEnabled = false;
      ctx.drawImage(this.tiles,0,0,this.tiles.width*step,this.tiles.height*step);
    }
    ctx.restore();
  }

  mosaics() {
    const boxes = [];
    for (const obj of this.canvas.getObjects()) {
      if (obj.mark !== "mosaic") continue;
      const {left,top,width,height} = obj.getBoundingRect();
      const min = {x:Math.max(0,Math.floor(left)), y:Math.max(0,Math.floor(top))};
      const max = {x:Math.min(this.width,Math.ceil(left+width)), y:Math.min(this.height,Math.ceil(top+height))};
      if (min.x < max.x && min.y < max.y) boxes.push({min,max});
    }
    return boxes;
  }

  configure(obj, mark) {
    if (mark) Object.assign(obj, {mark,ink:this.ink,weight:this.size});
    obj.set({cornerSize:9,cornerStyle:"circle",transparentCorners:false,cornerColor:"#007aff",
      cornerStrokeColor:"#fff",borderColor:"#007aff",padding:3,lockSkewingX:true,lockSkewingY:true});
    if (obj.mark === "mosaic") {
      obj.lockRotation = true;
      obj.setControlVisible("mtr",false);
    }
    if (obj.mark === "text") obj.hiddenTextareaContainer = this.dialog;
    return obj;
  }

  update() {
    const active = this.active();
    const selected = active && active.mark !== "mosaic";
    if (selected) { this.ink = active.ink; this.size = active.weight; }
    const hasMarks = !!this.canvas?.getObjects().length;
    const commands = {undo:this.index > 0,redo:this.index+1 < this.history.length,
      delete:!!active,reset:hasMarks || !!this.crop,copy:true,paste:true};
    for (const b of this.dialog.querySelectorAll("[data-mark],[data-ink],[data-size]")) {
      const {mark,ink,size} = b.dataset;
      if (mark === "cancel") { b.disabled = !!this.pending; continue; }
      b.disabled = this.busy || commands[mark] === false;
      if (mark in commands || mark?.startsWith("crop-")) continue;
      if (mark === "loupe" || mark === "compare") {
        b.setAttribute("aria-pressed",String(mark==="loupe" ? !!this.loupe : !!this.compare));
        if (mark==="compare" && !hasMarks) b.disabled = true;
        continue;
      }
      const pressed = mark ? mark === this.tool : ink ? ink === this.ink : Number(size) === this.size;
      b.setAttribute("aria-pressed",String(pressed));
      if (!mark && (this.tool === "mosaic" || active?.mark === "mosaic")) b.disabled = true;
    }
    this.stage.inert = this.busy;
    const hints = {
      select: en ? "Drag to move · Double-click text to edit" : "拖动调整位置 · 双击文字可修改",
      text: en ? "Click the image to type" : "点击图片添加文字",
      pen: en ? "Drag to draw" : "按住鼠标自由绘制",
      arrow: en ? "Drag to draw an arrow" : "拖动绘制箭头",
      rect: en ? "Drag to draw a rectangle" : "拖动绘制矩形",
      ellipse: en ? "Drag to draw an ellipse" : "拖动绘制椭圆",
      mosaic: en ? "Drag to pixelate an area" : "拖动框选马赛克区域"
    };
    this.hint.textContent = this.busy ? (en ? "Working…" : "正在处理…") : this.cropping ?
      (en ? "Drag to crop · Arrow keys to move · Enter to apply" : "拖动框选或调整边缘 · 方向键移动 · 回车应用") : this.compare ?
      (en ? "Before | After · Pixelation retained" : "左侧标注前，右侧标注后 · 保留马赛克") : active?.isEditing ?
      (en ? "Enter to finish · Shift+Enter for a new line" : "回车完成输入 · Shift+回车换行") : hints[this.tool];
  }

  choose(tool, obj) {
    const c = this.canvas;
    c.discardActiveObject();
    this.tool = tool;
    c.skipTargetFind = tool !== "select";
    c.defaultCursor = tool === "select" ? "default" : tool === "text" ? "text" : "crosshair";
    c.isDrawingMode = tool === "pen";
    if (c.isDrawingMode) {
      c.freeDrawingBrush = new fabric.PencilBrush(c);
      c.freeDrawingBrush.width = this.stroke();
      c.freeDrawingBrush.color = this.color();
    }
    if (obj) c.setActiveObject(obj);
    c.requestRenderAll();
    this.update();
  }

  restyle(ink, size) {
    const obj = this.active();
    if (ink) this.ink = ink;
    if (size !== undefined) this.size = Number(size);
    if (obj) {
      if (ink) obj.set(obj.mark === "text" ? "fill" : "stroke",this.color());
      if (size !== undefined) {
        if (obj.mark === "text") obj.set("fontSize",this.fontSize());
        else obj.set("strokeWidth",this.stroke());
      }
      Object.assign(obj,{ink:this.ink,weight:this.size});
      obj.setCoords();
      this.canvas.requestRenderAll();
      this.remember();
    } else this.choose(this.tool);
  }

  start({e,scenePoint}) {
    if (this.busy || e.button !== 0 || ["select","pen"].includes(this.tool)) return;
    this.from = scenePoint;
  }

  move({scenePoint}) {
    if (!this.from || this.tool === "text") return;
    const {x,y} = this.from;
    const frame = this.frame;
    const dx = Math.min(frame.left+frame.width,Math.max(frame.left,scenePoint.x))-x;
    const dy = Math.min(frame.top+frame.height,Math.max(frame.top,scenePoint.y))-y;
    const width = Math.abs(dx), height = Math.abs(dy);
    const c = this.canvas;
    if (this.draft) { c.remove(this.draft); this.draft = null; }
    const length = Math.hypot(dx,dy);
    if ((this.tool === "arrow" ? length : Math.min(width,height)) * c.getZoom() < 3) return;
    const style = {stroke:this.color(),strokeWidth:this.stroke(),fill:null,strokeLineCap:"round",strokeLineJoin:"round"};
    const middle = {originX:"center",originY:"center",left:x+dx/2,top:y+dy/2};
    let obj;
    if (this.tool === "arrow") {
      const tip = Math.min(length*0.4,Math.max(10*this.unit,this.stroke()*4));
      const tail = (sign) => [x+dx-(dx+sign*dy*0.56)*tip/length, y+dy-(dy-sign*dx*0.56)*tip/length];
      obj = new fabric.Path([["M",x,y],["L",x+dx,y+dy],["M",...tail(1)],["L",x+dx,y+dy],["L",...tail(-1)]],style);
    } else if (this.tool === "ellipse") {
      obj = new fabric.Ellipse({...style,...middle,rx:width/2,ry:height/2});
    } else {
      if (this.tool === "mosaic") Object.assign(style,{stroke:null,strokeWidth:0});
      obj = new fabric.Rect({...style,...middle,width,height});
    }
    this.draft = this.configure(obj,this.tool);
    c.add(obj);
  }

  end(event) {
    if (!this.from) return;
    this.move(event);
    const {x,y} = this.from;
    this.from = null;
    if (this.tool === "text") {
      const size = this.fontSize();
      const {left,top,width,height} = this.frame;
      const text = new fabric.IText("",{left:Math.max(left,Math.min(x,left+width-size)),top:Math.max(top,Math.min(y,top+height-size*1.2)),
        originX:"left",originY:"top",fontFamily:"sans-serif",fontSize:size,fontWeight:600,fill:this.color(),cursorColor:this.color()});
      this.canvas.add(this.configure(text,"text"));
      this.choose("select",text);
      text.enterEditing();
    } else if (this.draft) {
      this.choose("select",this.draft);
      this.draft = null;
      this.remember();
    }
  }

  finishText() {
    const active = this.active();
    if (active?.isEditing) active.exitEditing();
  }

  remove() {
    const obj = this.active();
    if (!obj) return;
    this.canvas.discardActiveObject();
    this.canvas.remove(obj);
    this.remember();
  }

  // 历史只包含裁切范围和原图坐标下的矢量对象，不复制背景图片或整幅画布。
  remember() {
    const objects = this.canvas.getObjects().map(obj => obj.toObject(["mark","ink","weight"]));
    const state = JSON.stringify({crop:this.crop,objects});
    if (state !== this.history[this.index]) {
      this.history.splice(this.index+1);
      this.history.push(state);
      if (this.history.length > 51) this.history.shift();
      this.index = this.history.length-1;
    }
    this.update();
  }

  async restore(delta) {
    const next = this.index+delta;
    if (next < 0 || next >= this.history.length || this.from) return;
    this.busy = true;
    this.update();
    try {
      const state = JSON.parse(this.history[next]);
      const objects = await fabric.util.enlivenObjects(state.objects);
      if (this.events.signal.aborted) return;
      this.canvas.clear();
      if (this.crop || state.crop) this.setCrop(state.crop);
      for (const obj of objects) this.canvas.add(this.configure(obj));
      this.index = next;
      this.choose("select");
    } catch {
      if (!this.events.signal.aborted) toast(en ? "Unable to restore edits" : "无法恢复编辑");
    } finally {
      if (!this.events.signal.aborted) {
        this.busy = false;
        this.update();
        this.stage.focus({preventScroll:true});
      }
    }
  }

  key(key, repeat=false) {
    if (this.pending) return true;
    const delta = {ArrowLeft:[-1,0],ArrowRight:[1,0],ArrowUp:[0,-1],ArrowDown:[0,1]}[key];
    if (this.cropping) {
      if (key === "Escape" || key === "Enter") {
        if (!repeat) this.finishCrop(key === "Enter");
        return true;
      }
      if (delta && !this.cropping.drag && document.activeElement === this.stage) {
        const r = this.cropping.rect;
        this.cropping.set({...r,left:r.left+delta[0],top:r.top+delta[1]});
        return true;
      }
      return false;
    }
    if (this.compare) {
      if (key === "Escape") { this.stopCompare(); return true; }
      if (key!=="Enter") return false;
      this.stopCompare();
    }
    if (this.active()?.isEditing) {
      if (!["Escape","Enter"].includes(key)) return false;
      this.finishText();
      this.stage.focus({preventScroll:true});
      return true;
    }
    if (key === "Escape") {
      if (this.loupe) this.stopLoupe(); else this.close();
      return true;
    }
    if (this.loupe?.key(key)) return true;
    if (this.busy || this.from) return true;
    if (key === "Enter") { if (!repeat) this.submit("paste"); return true; }
    if (key === "Delete" || key === "Backspace") { if (!repeat) this.remove(); return true; }
    const obj = this.active();
    if (obj && delta) {
      obj.set({left:obj.left+delta[0],top:obj.top+delta[1]});
      obj.setCoords();
      this.canvas.requestRenderAll();
      this.remember();
      return true;
    }
    return false;
  }

  async submit(action) {
    if (this.busy || this.from) return;
    this.stopLoupe();
    this.finishText();
    this.busy = true;
    this.update();
    try {
      const markup = await this.exportMarkup();
      if (this.events.signal.aborted) return;
      this.pending = requestID();
      this.update();
      send({action,id:this.id,mode:"annotated",requestID:this.pending,markup});
    } catch {
      if (this.events.signal.aborted) return;
      this.pending = "";
      this.busy = false;
      this.update();
      toast(en ? "Cannot export this image. Try a smaller area." : "图片导出失败，请尝试较小的裁切范围");
    }
  }

  async exportMarkup() {
    const c = this.canvas;
    const {left,top,width,height} = this.frame;
    const markup = {source:this.source};
    if (this.crop) markup.crop = {min:{x:left,y:top},max:{x:left+width,y:top+height}};
    if (!c.getObjects().length) {
      if (!this.crop) markup.original = true;
      return markup;
    }
    // 以原图坐标重绘，绕开设备像素比、预览缩放及浮点数向下取整。
    const viewport = c.viewportTransform;
    let layer;
    try {
      c.setViewportTransform([1,0,0,1,-left,-top]);
      layer = c.toCanvasElement(1,{width,height});
    } finally {
      c.setViewportTransform(viewport);
    }
    const blob = await new Promise(resolve => layer.toBlob(resolve,"image/png"));
    layer.width = layer.height = 0;
    if (!blob || blob.size > 8*1024*1024) throw new Error("PNG");
    const data = await new Promise((resolve,reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(reader.result);
      reader.onerror = reject;
      reader.readAsDataURL(blob);
    });
    return {...markup,layer:data.split(",")[1],mosaics:this.mosaics()};
  }

  result({RequestID,Success}) {
    if (!this.pending || this.pending !== RequestID) return;
    this.pending = "";
    if (Success) {
      this.close();
    } else {
      this.busy = false;
      this.update();
      this.stage.focus({preventScroll:true});
    }
  }
}
