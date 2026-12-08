import type { ReactNode } from 'react'
import './Markdown.css'

/**
 * README 표시용 최소 마크다운 렌더러 (라이브러리 없이).
 * 지원: 제목(#~###), 문단, 목록(-, 들여쓰기 2칸 중첩), 표, 코드 블록(```), 인용(>),
 *       인라인 `코드`, **굵게**, [링크](주소) (링크는 글자만 표시)
 * HTML 문자열을 만들지 않고 React 요소로 그리므로 문서 내용이 그대로 실행되지 않는다.
 */

type Block =
  | { kind: 'heading'; level: number; text: string }
  | { kind: 'para'; text: string }
  | { kind: 'list'; items: ListItem[] }
  | { kind: 'table'; head: string[]; rows: string[][] }
  | { kind: 'code'; text: string }
  | { kind: 'quote'; text: string }

interface ListItem {
  text: string
  children: ListItem[]
}

const splitRow = (line: string) =>
  line
    .trim()
    .replace(/^\||\|$/g, '')
    .split('|')
    .map((c) => c.trim())

function parse(src: string): Block[] {
  const lines = src.replace(/\r\n/g, '\n').split('\n')
  const blocks: Block[] = []
  let i = 0

  while (i < lines.length) {
    const line = lines[i]

    if (line.trim() === '') {
      i++
      continue
    }

    if (line.startsWith('```')) {
      const body: string[] = []
      i++
      while (i < lines.length && !lines[i].startsWith('```')) body.push(lines[i++])
      i++ // 닫는 ```
      blocks.push({ kind: 'code', text: body.join('\n') })
      continue
    }

    const h = /^(#{1,3})\s+(.*)$/.exec(line)
    if (h) {
      blocks.push({ kind: 'heading', level: h[1].length, text: h[2] })
      i++
      continue
    }

    if (line.trim().startsWith('|')) {
      const rows: string[][] = []
      while (i < lines.length && lines[i].trim().startsWith('|')) rows.push(splitRow(lines[i++]))
      const [head, sep, ...rest] = rows
      const hasSep = sep?.every((c) => /^:?-+:?$/.test(c)) ?? false
      blocks.push({ kind: 'table', head: head ?? [], rows: hasSep ? rest : rows.slice(1) })
      continue
    }

    if (line.startsWith('>')) {
      const body: string[] = []
      while (i < lines.length && lines[i].startsWith('>')) body.push(lines[i++].replace(/^>\s?/, ''))
      blocks.push({ kind: 'quote', text: body.join(' ') })
      continue
    }

    if (/^\s*- /.test(line)) {
      const root: ListItem[] = []
      const stack: { indent: number; items: ListItem[] }[] = [{ indent: -1, items: root }]
      while (i < lines.length && /^\s*- /.test(lines[i])) {
        const m = /^(\s*)- (.*)$/.exec(lines[i]) as RegExpExecArray
        const indent = m[1].length
        while (stack.length > 1 && indent <= stack[stack.length - 1].indent) stack.pop()
        const item: ListItem = { text: m[2], children: [] }
        stack[stack.length - 1].items.push(item)
        stack.push({ indent, items: item.children })
        i++
      }
      blocks.push({ kind: 'list', items: root })
      continue
    }

    const body: string[] = []
    while (i < lines.length && lines[i].trim() !== '' && !/^(#{1,3}\s|```|\||>|\s*- )/.test(lines[i])) body.push(lines[i++].trim())
    blocks.push({ kind: 'para', text: body.join(' ') })
  }
  return blocks
}

// 인라인: `코드`, **굵게**, [글자](링크)
function inline(text: string): ReactNode[] {
  const out: ReactNode[] = []
  const re = /`([^`]+)`|\*\*([^*]+)\*\*|\[([^\]]+)\]\([^)]*\)/g
  let last = 0
  let m: RegExpExecArray | null
  let k = 0
  while ((m = re.exec(text)) !== null) {
    if (m.index > last) out.push(text.slice(last, m.index))
    if (m[1] !== undefined) out.push(<code key={k++}>{m[1]}</code>)
    else if (m[2] !== undefined) out.push(<strong key={k++}>{inline(m[2])}</strong>)
    else out.push(<span key={k++}>{m[3]}</span>)
    last = re.lastIndex
  }
  if (last < text.length) out.push(text.slice(last))
  return out
}

function List({ items }: { items: ListItem[] }) {
  return (
    <ul>
      {items.map((it, i) => (
        <li key={i}>
          {inline(it.text)}
          {it.children.length > 0 && <List items={it.children} />}
        </li>
      ))}
    </ul>
  )
}

export function Markdown({ source }: { source: string }) {
  return (
    <div className="md">
      {parse(source).map((b, i) => {
        switch (b.kind) {
          case 'heading':
            return b.level === 1 ? <h1 key={i}>{inline(b.text)}</h1> : b.level === 2 ? <h2 key={i}>{inline(b.text)}</h2> : <h3 key={i}>{inline(b.text)}</h3>
          case 'para':
            return <p key={i}>{inline(b.text)}</p>
          case 'quote':
            return <blockquote key={i}>{inline(b.text)}</blockquote>
          case 'code':
            return (
              <pre key={i}>
                <code>{b.text}</code>
              </pre>
            )
          case 'list':
            return <List key={i} items={b.items} />
          case 'table':
            return (
              <div key={i} className="md-table">
                <table>
                  <thead>
                    <tr>
                      {b.head.map((c, j) => (
                        <th key={j}>{inline(c)}</th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {b.rows.map((r, j) => (
                      <tr key={j}>
                        {r.map((c, n) => (
                          <td key={n}>{inline(c)}</td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )
        }
      })}
    </div>
  )
}
