(() => {
  "use strict";
  const $ = id => document.getElementById(id);
  const el = (tag, text, parent) => {
    const node = document.createElement(tag);
    node.textContent = text;
    parent.append(node);
    return node;
  };
  const svg = (parent, tag, attrs, text = "") => {
    const node = document.createElementNS("http://www.w3.org/2000/svg", tag);
    for (const [key, value] of Object.entries(attrs)) node.setAttribute(key, value);
    node.textContent = text;
    parent.append(node);
    return node;
  };
  const pretty = name => name.split(".").pop().replaceAll("_", " ").replace(/^./, s => s.toUpperCase());
  const serial = i => String(i + 1).padStart(2, "0");
  const proofs = data.Proofs;
  const heading = p => data.labels?.[p.Name] || pretty(p.Name);
  const files = proofs.flatMap(p => p.Files);
  $("title").textContent = document.title = data.title;
  $("print").onclick = () => window.print();
  $("counts").textContent = [
    proofs.length + (proofs.length === 1 ? " theorem" : " theorems"),
    files.length + (files.length === 1 ? " module" : " modules"),
    files.reduce((s, f) => s + f.loc, 0).toLocaleString("en-US") + " lines of Lean"
  ].join("   /   ");
  if (data.formula) {
    $("formula").hidden = false;
    try {
      katex.render(data.formula, $("formula"), {output:"mathml", displayMode:true,
        maxExpand:500, maxSize:8, trust:false, throwOnError:true});
    } catch {
      $("formula").textContent = data.formula;
      $("formula").classList.add("math-error");
    }
  }

  function chart() {
    const config = data.chart || {
      title:"Proof size by theorem", source:"Solution lines from the verification receipts.",
      axis:"Theorem", current:"Lines of Lean",
      points:proofs.map((p,i) => ({label:serial(i),current:p.Files.reduce((s,f) => s+f.loc,0)}))
    };
    const plot = $("chart"), points = config.points;
    const series = config.prior ? ["prior","current"] : ["current"];
    $("chart-title").textContent = config.title;
    $("source").textContent = config.source;
    const numbers = points.flatMap(d => series.map(s => d[s]));
    const top = Math.max(...numbers,0), bottom = Math.min(...numbers,0);
    const unit = 10 ** Math.floor(Math.log10((top-bottom || 1) / 4));
    const step = Math.ceil((top-bottom || 1) / (4*unit))*unit;
    const hi = Math.ceil(top/step)*step, lo = Math.floor(bottom/step)*step;
    const x = i => points.length === 1 ? 280 : 66 + 432*i/(points.length-1);
    const y = v => 164 - 146*(v-lo)/(hi-lo || 1);
    const fmt = n => Number(n.toPrecision(5)).toString().replace("-", "−");
    for (let i=0; i<=Math.round((hi-lo)/step); i++) {
      const value = lo + step*i;
      svg(plot, "path", {d:"M62 "+y(value)+"H508",class:"rule"});
      svg(plot, "text", {x:52,y:y(value)+5,"text-anchor":"end"}, fmt(value));
      if (lo===hi) break;
    }
    points.forEach((d,i) => {
      if (i % Math.ceil(points.length/8) === 0 || i===points.length-1)
        svg(plot, "text", {x:x(i),y:191,"text-anchor":"middle"},d.label);
    });
    const cursor = svg(plot,"line",{y1:12,y2:164,class:"cursor"});
    const markers = {};
    for (const s of series) {
      const legend = el("span",config[s],$("legend"));
      legend.className = s;
      svg(plot,"polyline",{points:points.map((d,i)=>x(i)+","+y(d[s])).join(" "),class:s});
      points.forEach((d,i) => {
        const dot = svg(plot,"circle",{cx:x(i),cy:y(d[s]),r:3.4,class:s});
        svg(dot,"title",{},config[s]+" · "+d.label+" · "+d[s]);
      });
      markers[s]=svg(plot,"circle",{r:6,class:s});
    }
    const slider = $("point");
    slider.max = points.length-1;
    slider.hidden = points.length===1;
    function read(i) {
      const d = points[i];
      slider.value = i;
      cursor.setAttribute("x1", x(i));
      cursor.setAttribute("x2", x(i));
      $("reading").textContent = config.axis+" = "+d.label;
      for (const s of series) {
        markers[s].setAttribute("cx", x(i));
        markers[s].setAttribute("cy", y(d[s]));
        el("span", fmt(d[s]), $("reading")).className=s;
      }
      slider.setAttribute("aria-valuetext", $("reading").innerText);
    }
    slider.oninput=()=>read(+slider.value);
    plot.onpointermove = plot.onclick = event => {
      const local = new DOMPoint(event.clientX,event.clientY).matrixTransform(plot.getScreenCTM().inverse());
      read(Math.min(points.length-1,Math.max(0,Math.round((local.x-66)/432*(points.length-1)))));
    };
    read(points.length-1);
  }
  chart();

  let paper, current, nodeID;
  const node = () => current.Nodes[nodeID];
  function source(goal) {
    $("proof").setAttribute("aria-pressed",!goal);
    $("goal").setAttribute("aria-pressed",goal);
    $("location").textContent = goal ? "Challenge.lean" : node().File+" · line "+node().Line;
    const code = $("code");
    code.replaceChildren();
    const text = goal ? current.Goal : node().Source;
    for (const part of text.split(/(\b(?:theorem|def|lemma|by|intro|exact|apply|have|refine|obtain|show|simp|rw|using|fun|let|where|constructor)\b)/g).entries()) {
      if (part[0]%2) el("b",part[1],code);
      else code.append(part[1]);
    }
    code.parentNode.scrollTop=code.parentNode.scrollLeft=0;
  }
  function graph() {
    $("graph").replaceChildren();
    const deps = node().Deps;
    const branches = deps.length;
    const height = Math.max(150, branches*80+18);
    const plot = svg($("graph"),"svg",{viewBox:"0 0 520 "+height,role:"group","aria-label":"Direct dependencies"});
    const mid = height/2;
    const row = i => mid + 80*(i-(branches-1)/2);
    function vertex(id,x,y,active) {
      const n = current.Nodes[id];
      const group = svg(plot,"g",{class:active?"vertex active":"vertex",transform:"translate("+x+" "+y+")"});
      svg(group,"title",{},n.Name);
      svg(group,"rect",{x:0,y:-34,width:220,height:68,rx:5});
      svg(group,"text",{x:14,y:-8,class:"kind"},n.Kind+"  ·  L"+n.Line);
      const name = id===current.Target ? heading(current) : pretty(n.Name);
      const label=svg(group,"text",{x:14,y:15},name);
      let len=label.textContent.length;
      while (len>0 && label.getComputedTextLength()>194) label.textContent=name.slice(0,--len)+"…";
      if (!active) {
        group.setAttribute("tabindex","0");
        group.setAttribute("role","button");
        group.setAttribute("aria-label",n.Name);
        group.onclick=()=>select(id);
        group.onkeydown=e=>{
          if (e.key==="Enter" || e.key===" ") {e.preventDefault();select(id);$("reset").focus();}
        };
      }
    }
    deps.forEach((id,i)=>{
      const end=row(i);
      svg(plot,"path",{d:"M224 "+mid+" C267 "+mid+" 251 "+end+" 296 "+end,class:"edge"});
      svg(plot,"path",{d:"M287 "+(end-4)+"l8 4-8 4",class:"edge"});
      vertex(id,296,end,false);
    });
    vertex(nodeID,branches?4:150,mid,true);
    $("graph-note").textContent = branches ? "Direct source references · "+branches+" dependencies" : "No further local references found in this declaration.";
    $("reset").disabled=nodeID===current.Target;
    if (!$("reset").disabled) $("reset").textContent="Back to theorem";
    else $("reset").textContent="Theorem root";
    const viewport=$("graph");
    viewport.scrollTop=(viewport.scrollHeight-viewport.clientHeight)/2;
  }
  function search() {
    const query=$("search").value.toLowerCase().replaceAll(" ","_");
    const list=$("results");
    list.replaceChildren();
    current.Nodes.forEach((n,i)=>{
      if (!n.Name.toLowerCase().includes(query)) return;
      const button=el("button",pretty(n.Name),list);
      button.title=n.Name;
      button.setAttribute("aria-pressed",i===nodeID);
      button.onclick=()=>{select(i);$("index").open=false;$("proof").focus({preventScroll:true});};
      el("small",n.Kind+" · "+n.File,button);
    });
    if (!list.children.length) el("p","No declarations match this search.",list);
  }
  function select(id) {
    nodeID=id;
    graph();
    source(false);
    search();
    history.replaceState(null,"","#"+(paper+1)+"."+(nodeID+1));
  }
  function choose(index,id) {
    paper=index;
    current=proofs[index];
    $("position").textContent=serial(index)+" / "+serial(proofs.length-1);
    [...$("proofs").children].forEach((b,i)=>b.setAttribute("aria-pressed",i===index));
    $("index-label").textContent="All declarations ("+current.Nodes.length+")";
    $("search").value="";
    const audit=$("audit");
    audit.replaceChildren();
    const line=(title,value)=>{el("strong",title,audit);el("span",value,audit);};
    line("Target",current.Nodes[current.Target].Name);
    line("Axioms",current.Axioms.join(" · ")||"None");
    line("Kernel",current.Lean);
    line("Elapsed",(current.ElapsedMS/1000).toFixed(2)+" seconds");
    line("Receipt",current.ReceiptSHA);
    line("Challenge.lean",current.ChallengeSHA);
    for (const f of current.Files) line(f.path,f.sha256);
    line("Scope","File hashes checked on export. The receipt covers the target theorem. Edges are inferred from source names.");
    select(current.Nodes[id]?id:current.Target);
  }
  proofs.forEach((p,i)=>{
    const button=el("button","",$("proofs"));
    el("small",serial(i),button);
    el("span",heading(p),button);
    button.title=p.Name;
    button.onclick=()=>choose(i);
  });
  $("reset").onclick=()=>select(current.Target);
  $("search").oninput=search;
  $("proof").onclick=()=>source(false);
  $("goal").onclick=()=>source(true);
  const [p,n]=location.hash.slice(1).split(".").map(x=>Number(x)-1);
  choose(proofs[p]?p:0,n);
})();
