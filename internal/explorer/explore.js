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
  $("print").onclick = () => window.print();
  if (data.audit_status) {
    runExplorer();
    return;
  }
  const proofs = data.Proofs;
  const heading = p => data.labels?.[p.Name] || pretty(p.Name);
  const files = proofs.flatMap(p => p.Files);
  $("title").textContent = document.title = data.title;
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
    showCode($("code"), goal ? current.Goal : node().Source);
  }
  function showCode(code, text) {
    code.replaceChildren();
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

  function runExplorer() {
    document.querySelector("main").replaceWith($("run-page").content.cloneNode(true));
    document.querySelector("footer").firstChild.textContent = "Autoresearcher";
    document.title = data.resolved_proof_decl + " · Proof DAG";
    const nodes = new Map(data.declarations.map(d => [d.name, {...d, up:[], down:[], claims:[]}]));
    const target = nodes.get(data.resolved_proof_decl);
    const layers = [];
    let references = 0;
    for (const d of nodes.values()) {
      (layers[d.dep_depth] ??= []).push(d);
      for (const name of d.dependencies) {
        const prerequisite = nodes.get(name);
        prerequisite.down.push(d);
        d.up.push(prerequisite);
        references++;
      }
    }
    $("run-counts").textContent = `${nodes.size} declarations  /  ${references} references  /  ${layers.length} layers`;
    reviewStrip();
    const buttons = new Map();
    $("claim-count").textContent = data.claims.length + (data.claims.length === 1 ? " claim" : " claims");
    for (const c of data.claims) {
      const d = nodes.get(c.lean_decl);
      d.claims.push(c);
      const button = el("button", "", $("claims"));
      el("code", c.tex_label, button);
      if (c.audit) chip(button, c.audit.verdict, c.audit.verdict === "PASS");
      el("small", c.lean_decl, button);
      button.onclick = () => select(d, c);
      buttons.set(c, button);
    }
    const highlight = proofDAG(layers, select);
    function select(d, claim = d.claims[0]) {
      highlight(d);
      for (const [c, button] of buttons) button.setAttribute("aria-pressed", c === claim);
      if (claim) reveal($("claims"), buttons.get(claim));
      statement(claim);
      $("target").disabled = d === target && claim === target.claims[0];
      $("declaration").textContent = d.name;
      $("visibility").textContent = d.visibility + " " + d.kind;
      $("run-location").textContent = `${d.file}:${d.line_start}-${d.line_end}`;
      showCode($("run-code"), d.source);
      $("recursion").textContent = d.recursive_dependencies.length ?
        "Recursive references outside the DAG: " + d.recursive_dependencies.join(", ") : "";
    }
    $("target").onclick = () => select(target);
    select(target);
  }

  // Scroll only the local viewport, not the whole page or the other inspector.
  function reveal(view, item) {
    const bounds = view.getBoundingClientRect(), rect = item.getBoundingClientRect();
    if (rect.left < bounds.left || rect.right > bounds.right)
      view.scrollLeft += rect.left - bounds.left + (rect.width - bounds.width) / 2;
    if (rect.top < bounds.top || rect.bottom > bounds.bottom)
      view.scrollTop += rect.top - bounds.top + (rect.height - bounds.height) / 2;
  }

  function chip(parent, text, pass) {
    el("span", text, parent).className = "chip " + (pass === undefined ? "" : pass ? "pass" : "fail");
  }
  function reviewStrip() {
    const hashes = $("digests");
    function binding(file, hash) {
      el("dt", file, hashes);
      el("dd", hash, hashes);
    }
    binding("Challenge.lean", data.challenge_sha256);
    binding("audit-receipt.json", data.audit_receipt_sha256);
    const strip = $("citation-strip"), counts = data.citation_summary;
    chip($("run-review"), data.audit_status);
    if (!counts) {
      strip.append(" · awaiting review");
      el("p", "The draft does not include a statement audit.", $("citation-list"));
      return;
    }
    binding("statement_audit.json", data.statement_audit_sha256);
    chip($("run-review"), data.verdict, data.verdict === "APPROVE" || data.verdict === "PASS");
    const citations = data.citation_semantics || [];
    strip.append(` · ${counts.verified}/${citations.length} verified`);
    for (const kind of ["misattributed", "unsupported"]) {
      if (counts[kind]) chip(strip, counts[kind] + " " + kind, false);
    }
    if (!citations.length) el("p", "No citation occurrences in this review.", $("citation-list"));
    for (const c of citations) {
      const item = el("article", "", $("citation-list"));
      el("strong", `${c.bib_key} · paper.tex:${c.tex_line} · ${c.citation_role}`, item);
      chip(item, c.semantic_status, c.semantic_status === "verified");
      el("p", c.claimed_fact, item);
      if (c.evidence_quote) el("q", c.evidence_quote, item);
      if (c.source_pdf_sha256) el("small", `Page ${c.physical_page} · ${c.source_pdf_sha256}`, item);
    }
  }

  function statement(c) {
    const box = $("statement");
    box.replaceChildren();
    if (!c) {
      el("p", "No paper claim is mapped to this declaration.", box);
      return;
    }
    el("h3", [c.environment, c.tex_label].filter(Boolean).join(" · "), box);
    mathText(el("p", "", box), c.latex);
    const raw = el("details", "", box);
    el("summary", "LaTeX source", raw);
    el("code", c.latex, raw);
    const a = c.audit, checks = el("div", "", box);
    checks.className = "checks";
    if (!a) {
      chip(checks, data.citation_summary ? "No audit entry" : data.audit_status);
      return;
    }
    chip(checks, a.verdict, a.verdict === "PASS");
    chip(checks, a.vacuousness_check, a.vacuousness_check === "non_vacuous");
    const matches = el("div", "", checks);
    for (const key of ["hypotheses", "quantifiers", "constants"]) {
      const match = a[key + "_match"];
      chip(matches, (match ? "✓ " : "× ") + key, match);
    }
    if (a.vacuousness_witness) el("p", "Witness: " + a.vacuousness_witness, box);
    if (a.notes) el("p", "Review notes: " + a.notes, box);
  }

  // Never interpret prose as HTML. Render only paired math delimiters, with a
  // literal source fallback for unsupported macros or incomplete expressions.
  function mathText(parent, text) {
    const pairs = new Map([["$", "$"], ["$$", "$$"], ["\\(", "\\)"], ["\\[", "\\]"]]);
    const tokens = /\\[\\$()[\]]|\$\$?|\\(?:begin|end)\{(?:align|equation|gather)\*?\}/g;
    let start = 0, body = 0, end = "", display = false;
    for (const {0: token, index} of text.matchAll(tokens)) {
      if (!end) {
        const env = token.startsWith("\\begin");
        end = env ? token.replace("begin", "end") : pairs.get(token);
        if (!end) continue;
        parent.append(text.slice(start, index));
        start = index;
        body = env ? index : index + token.length;
        display = env || token === "$$" || token === "\\[";
      } else if (token === end) {
        const after = index + token.length, span = el("span", "", parent);
        try {
          katex.render(text.slice(body, body === start ? after : index), span,
            {output:"mathml", displayMode:display, trust:false, strict:"error", maxExpand:500, maxSize:8, throwOnError:true});
        } catch {
          span.textContent = text.slice(start, after);
        }
        start = after;
        end = "";
      }
    }
    parent.append(text.slice(start));
  }

  function proofDAG(layers, select) {
    const all = layers.flat(), narrow = matchMedia("(max-width: 600px)");
    let edges = drawLayers(layers, select, narrow.matches), selected;
    narrow.onchange = () => {
      edges = drawLayers(layers, select, narrow.matches);
      if (selected) highlight(selected);
    };
    return highlight;

    function highlight(focus) {
      selected = focus;
      const up = cone(focus, "up"), down = cone(focus, "down");
      for (const d of all) {
        d.vertex.setAttribute("aria-pressed", d === focus);
        d.vertex.classList.toggle("upstream", d !== focus && up.has(d));
        d.vertex.classList.toggle("downstream", d !== focus && down.has(d));
      }
      for (const {from, to, path} of edges) {
        path.classList.toggle("upstream", up.has(from) && up.has(to));
        path.classList.toggle("downstream", down.has(from) && down.has(to));
      }
      $("cone").replaceChildren();
      el("span", (up.size - 1) + " upstream", $("cone")).className = "upstream";
      el("span", (down.size - 1) + " downstream", $("cone")).className = "downstream";
      reveal($("dag-window"), focus.vertex);
    }
  }

  function drawLayers(layers, select, vertical) {
    const plot = $("proof-dag"), width = vertical || layers.length > 4 ? 156 : 174;
    const size = vertical ? 58 : width, row = vertical ? width + 14 : 80;
    const rows = layers.reduce((max, layer) => Math.max(max, layer.length), 1);
    const across = rows * row + 48, along = layers.length * (size + 46) - 10;
    const [w, h] = vertical ? [across, along] : [along, across];
    plot.replaceChildren();
    plot.setAttribute("width", w);
    plot.style.minWidth = .85 * w + "px";
    plot.setAttribute("viewBox", `0 0 ${w} ${h}`);
    // Work along the dependency axis. On phones transpose the paths, not the text.
    const paths = svg(plot, "g", vertical ? {transform:"matrix(0 1 1 0 0 0)"} : {});
    const edges = [];
    layers.forEach((layer, i) => layer.forEach((d, j) => {
      d.x = 18 + i * (size + 46);
      d.y = across / 2 + row * (j - (layer.length - 1) / 2);
      for (const from of d.up) {
        const path = edgePath(from, d, size, across);
        edges.push({from, to:d, path:svg(paths, "path", {d:path, class:"dag-edge"})});
      }
      const x = vertical ? d.y - width / 2 : d.x, y = vertical ? d.x + 29 : d.y;
      d.vertex = dagVertex(plot, d, width, select);
      d.vertex.setAttribute("transform", `translate(${x} ${y})`);
    }));
    return edges;
  }

  function cone(start, direction) {
    const seen = new Set([start]);
    for (const d of seen) for (const next of d[direction]) seen.add(next);
    return seen;
  }
  function edgePath(from, to, width, height) {
    const x = from.x + width, y = from.y, u = to.x - 3, v = to.y;
    let path = `M${x} ${y}`;
    if (to.dep_depth === from.dep_depth + 1) {
      path += ` C${x+24} ${y} ${u-24} ${v} ${u} ${v}`;
    } else {
      // Route long references outside the intervening layers, not through nodes.
      const lane = 10 + 5 * ((from.dep_depth + to.dep_depth) % 4);
      const bend = y + v <= height ? lane : height - lane;
      path += ` C${x+32} ${y} ${x+12} ${bend} ${x+42} ${bend} H${u-42} C${u-12} ${bend} ${u-32} ${v} ${u} ${v}`;
    }
    return path + ` m-6 -4 l6 4 -6 4`;
  }
  function auditBadge(g, claims, width) {
    // A passing claim must not mask a failed or unaudited sibling.
    let label = "PASS", state = "pass";
    if (claims.some(c => c.audit && c.audit.verdict !== "PASS")) {
      label = claims.some(c => c.audit?.verdict === "FATAL") ? "FATAL" : "Review";
      state = "fail";
    } else if (claims.some(c => !c.audit)) {
      label = data.audit_status === "pending_pc" ? "Pending" : "Missing";
      state = "pending";
    }
    g.setAttribute("aria-description", "Statement audit: " + label);
    const badge = svg(g, "g", {class:"audit-badge " + state, transform:`translate(${width-64} -23)`});
    svg(badge, "rect", {width:56, height:18, rx:3});
    svg(badge, "text", {x:28, y:13, "text-anchor":"middle"}, label);
  }
  function dagVertex(plot, d, width, select) {
    const g = svg(plot, "g", {class:"dag-node", role:"button", tabindex:0, "aria-label":d.name});
    svg(g, "title", {}, `${d.name} · ${d.file}:${d.line_start}-${d.line_end}`);
    svg(g, "rect", {x:0, y:-29, width, height:58, rx:4});
    const target = d.name === data.resolved_proof_decl;
    const prefix = d.claims.length || d.visibility === "public" ? "" : d.visibility + " ";
    svg(g, "text", {x:12, y:-10, class:"kind"}, target ? "Target" : prefix + d.kind);
    if (d.claims.length) auditBadge(g, d.claims, width);
    const limit = Math.floor((width - 24) / 8);
    const short = d.name.length <= limit ? d.name : d.name.split(".").pop();
    const letters = Array.from(short);
    const caption = letters.length <= limit ? short : letters.slice(0, limit - 1).join("") + "…";
    svg(g, "text", {x:12, y:14}, caption);
    g.onclick = () => select(d);
    g.onkeydown = event => {
      if (event.key === "Enter" || event.key === " ") {
        event.preventDefault();
        select(d);
      }
    };
    return g;
  }
})();
