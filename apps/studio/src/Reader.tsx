import { createContext, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { Expand, MessageSquarePlus } from 'lucide-react'
import katex from 'katex'
import { useArtifact } from './live'
import { documents, paperNames, paperPath, runPath, type Paper } from './model'
import { useStudy } from './study'
import { display, inlineParts } from './safety'
import { paperMacros, renderMath, statementBody, type Macros } from './math'
import { Dialog, Icon, Pending, Select } from './ui'

const Definitions = createContext<Macros>({})
function MathText({ tex, block }: { tex: string; block: boolean }) {
  const ref = useRef<HTMLSpanElement>(null)
  const macros = useContext(Definitions)
  useLayoutEffect(() => {
    const el = ref.current!
    el.classList.remove('math-fallback')
    try {
      renderMath(tex, block, macros, (source, options) => katex.render(source, el, options))
      // Preserve accessible MathML without duplicating the raw TeX in copied text.
      el.querySelector('annotation[encoding="application/x-tex"]')?.remove()
    } catch {
      el.textContent = 'Formula unavailable'
      el.classList.add('math-fallback')
    }
  }, [tex, block, macros])
  return <span className={block ? 'formula block' : 'formula'} ref={ref} />
}
function Inline({ text }: { text: string }) {
  return inlineParts(display(text)).map((s, i) => {
    if (i % 2 === 0) return s
    if (s.startsWith('`')) return <code key={i}>{s.slice(1, -1)}</code>
    if (s.startsWith('**')) return <strong key={i}><Inline text={s.slice(2, -2)} /></strong>
    if (s.startsWith('*')) return <em key={i}><Inline text={s.slice(1, -1)} /></em>
    const block = s.startsWith('$$')
    return <MathText key={i} tex={block ? s.slice(2, -2) : s.slice(1, -1)} block={block} />
  })
}
export function Statement({ text, paper }: { text: string; paper: string }) {
  const macros = useMemo(() => paperMacros(paper), [paper])
  return <Definitions.Provider value={macros}>
    <article className="prose statement">{statementBody(text).split('\\item').map((s, i) => <p key={i}>
      {i > 0 && <strong>{i}. </strong>}<Inline text={s.trim()} />
    </p>)}</article>
  </Definitions.Provider>
}
function tableRow(line: string) {
  const cells = ['']
  for (const [i, token] of inlineParts(line.slice(1).replace(/\|$/, '')).entries()) {
    // Keep math delimiters such as |x| and literal code spans inside the cell.
    const parts = i % 2 ? [token] : token.split('|')
    cells[cells.length - 1] += parts[0]
    for (const part of parts.slice(1)) cells.push(part)
  }
  return cells
}
function Markdown({ text, file }: { text: string; file: Paper }) {
  const { run, annotate } = useStudy()
  const path = paperPath(file)
  const texPath = paperPath('paper.tex')
  const paper = useArtifact(`${runPath(run.id)}/documents/paper.tex`, run.integrity_issues.includes(texPath) ? '' : run.files[texPath])
  const macros = useMemo(() => paperMacros(typeof paper.data === 'string' ? paper.data : ''), [paper.data])
  return <Definitions.Provider value={macros}><article className="prose" lang={file === 'DEFENSE_RU.md' ? 'ru' : 'en'}>
    {text.trim().split(/\n\s*\n/).map((block, i) => {
      if (block.startsWith('```') || block.startsWith('┌')) return <pre key={i}>{display(block.replace(/^```[^\n]*\n|\n```$/g, ''))}</pre>
      if (block.startsWith('# ')) return <h1 key={i}><Inline text={block.slice(2)} /></h1>
      if (/^##+ /.test(block)) {
        const section = block.replace(/^#+ /, '')
        return <h2 key={i}><span><Inline text={section} /></span>
          <Icon label={`Annotate ${display(section)}`} onClick={() => annotate(`${path}#${section}`, run.files[path])}><MessageSquarePlus /></Icon>
        </h2>
      }
      if (/^(?:\d+\.|-) /.test(block)) {
        const List = block.startsWith('-') ? 'ul' : 'ol'
        return <List key={i}>{block.split(/\n(?=(?:\d+\.|-) )/).map((entry, k) => <li key={k}>
          <Inline text={entry.replace(/^(?:\d+\.|-) /, '')} />
        </li>)}</List>
      }
      if (block.startsWith('|')) return <div className="scroll" key={i}><table><tbody>
        {block.split('\n').filter(line => !/^\|[ :|-]+$/.test(line)).map((row, r) => <tr key={r}>
          {tableRow(row).map((cell, c) => <td key={c}><Inline text={cell} /></td>)}
        </tr>)}
      </tbody></table></div>
      return <p key={i}><Inline text={block} /></p>
    })}
  </article></Definitions.Provider>
}
function Tex({ text }: { text: string }) {
  const { view, run } = useStudy()
  const first = useRef<HTMLSpanElement>(null)
  const focus = run.claims.find(c => c.tex_label === view.focus?.tex_label)
  useLayoutEffect(() => { first.current?.scrollIntoView({ block: 'start' }) }, [focus?.start, text])
  return <pre className="tex">{display(text).split('\n').map((line, i) => <span key={i} ref={i + 1 === focus?.start ? first : undefined}
    className={focus && i + 1 >= focus.start && i + 1 <= focus.end ? 'selected' : ''}><i>{i + 1}</i>{line}{'\n'}</span>)}</pre>
}
function PDF({ blob }: { blob: Blob }) {
  const [url, set] = useState('')
  useEffect(() => {
    const next = URL.createObjectURL(blob)
    set(next)
    return () => URL.revokeObjectURL(next)
  }, [blob])
  if (!url) return <Pending />
  return <div className="pdf">
    <div className="row"><a href={url} target="_blank" rel="noopener noreferrer">Open in new tab</a><span className="grow" />
      <a href={url} download="paper.pdf">Download PDF</a></div>
    <iframe title="Research manuscript" src={`${url}#view=FitH`} />
  </div>
}
export function Reader() {
  const { run, view, read, annotate } = useStudy()
  const [wide, expand] = useState(false)
  const files = documents(run)
  const file = view.paper && files.includes(view.paper) ? view.paper : files[0]
  const path = paperPath(file)
  const resource = useArtifact(`${runPath(run.id)}/${file === 'paper.pdf' ? 'pdf' : `documents/${file}`}`, run.files[path])
  if (!file) return <div className="empty">No paper or reports yet.</div>
  const data = resource.data
  const content = <section className="reader">
    <div className="row paper-tools">
      <Select<Paper> label="Document" value={file} title={file} options={files.map(value => ({ value, label: paperNames[value] }))} onChange={name => read(name)} />
      <Icon disabled={!data} label="Annotate document" onClick={() => annotate(path, run.files[path])}><MessageSquarePlus /></Icon>
      {!wide && <Icon label="Expand reader" onClick={() => expand(true)}><Expand /></Icon>}
    </div>
    <div className="paper-scroll scroll" key={file + run.files[path]}>
      {data === undefined ? <Pending {...resource} /> : data instanceof Blob ? <PDF blob={data} />
        : file === 'paper.tex' ? <Tex text={data} /> : <Markdown text={data} file={file} />}
    </div>
  </section>
  return wide ? <Dialog title="Paper" className="wide" close={() => expand(false)}>{content}</Dialog> : content
}
