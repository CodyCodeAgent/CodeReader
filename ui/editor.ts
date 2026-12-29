import { commentMarks } from './commentMarks'
import {
  EditorView,
  lineNumbers,
  highlightActiveLine,
  highlightActiveLineGutter,
  keymap,
} from '@codemirror/view'
import { EditorState, type Extension } from '@codemirror/state'
import { defaultKeymap } from '@codemirror/commands'
import { searchKeymap, highlightSelectionMatches } from '@codemirror/search'
import {
  HighlightStyle,
  bracketMatching,
  foldGutter,
  foldKeymap,
  syntaxHighlighting,
  StreamLanguage,
} from '@codemirror/language'
import { tags as t } from '@lezer/highlight'
import { go } from '@codemirror/lang-go'
import { javascript } from '@codemirror/lang-javascript'
import { json } from '@codemirror/lang-json'
import { python } from '@codemirror/lang-python'
import { yaml } from '@codemirror/legacy-modes/mode/yaml'
import { diff } from '@codemirror/legacy-modes/mode/diff'
import { shell } from '@codemirror/legacy-modes/mode/shell'
import { mySQL } from '@codemirror/legacy-modes/mode/sql'
import { protobuf } from '@codemirror/legacy-modes/mode/protobuf'

const colors = HighlightStyle.define([
  { tag: t.comment, color: 'var(--comment)', fontStyle: 'italic' },
  { tag: [t.keyword, t.modifier, t.operatorKeyword], color: 'var(--purple)' },
  { tag: [t.number, t.bool, t.null, t.atom], color: 'var(--orange)' },
  { tag: [t.string, t.regexp], color: 'var(--green)' },
  { tag: [t.function(t.variableName), t.function(t.propertyName), t.labelName], color: 'var(--blue)' },
  { tag: [t.typeName, t.className, t.namespace], color: 'var(--teal)' },
  {
    tag: t.inserted,
    color: 'var(--green)',
    backgroundColor: 'color-mix(in srgb,var(--green) 11%,transparent)',
  },
  { tag: t.deleted, color: 'var(--red)', backgroundColor: 'color-mix(in srgb,var(--red) 11%,transparent)' },
  { tag: t.invalid, color: 'var(--red)' },
  { tag: [t.meta, t.processingInstruction], color: 'var(--muted)' },
])
function syntax(ext: string): Extension {
  switch (ext) {
    case 'go':
      return go()
    case 'json':
    case 'jsonc':
      return json()
    case 'js':
    case 'jsx':
    case 'ts':
    case 'tsx':
    case 'mjs':
      return javascript({ jsx: ext.endsWith('x'), typescript: ext.startsWith('t') })
    case 'py':
      return python()
    case 'yaml':
    case 'yml':
      return StreamLanguage.define(yaml)
    case 'diff':
      return StreamLanguage.define(diff)
    case 'sh':
    case 'bash':
      return StreamLanguage.define(shell)
    case 'sql':
      return StreamLanguage.define(mySQL)
    case 'proto':
    case 'thrift':
      return StreamLanguage.define(protobuf)
    default:
      return []
  }
}

export function readOnlyCode(ext: string, jump: () => void): Extension {
  return [
    EditorState.readOnly.of(true),
    EditorView.editable.of(false),
    EditorView.contentAttributes.of({ tabindex: '0' }),
    lineNumbers(),
    commentMarks,
    highlightActiveLineGutter(),
    highlightActiveLine(),
    bracketMatching(),
    highlightSelectionMatches(),
    syntaxHighlighting(colors),
    syntax(ext),
    EditorView.domEventHandlers({
      mousedown: (event, v) => {
        if ((event.ctrlKey || event.metaKey) && event.button === 0) {
          const pos = v.posAtCoords(event)
          if (pos != null) {
            event.preventDefault()
            v.dispatch({ selection: { anchor: pos } })
            jump()
            return true
          }
        }
      },
    }),
  ]
}

export function selectLine(v: EditorView, n: number) {
  const line = v.state.doc.line(Math.max(1, Math.min(v.state.doc.lines, n || 1)))
  v.dispatch({
    selection: { anchor: line.from },
    effects: EditorView.scrollIntoView(line.from, { y: n > 1 ? 'center' : 'start' }),
  })
}

export class Reader {
  view: EditorView
  constructor(
    parent: HTMLElement,
    private move: (line: number, col: number) => void,
    private jump: () => void,
  ) {
    this.view = new EditorView({ parent })
  }
  show(text: string, ext: string, line: number) {
    // A read-only view can retain the browser selection after losing focus.
    // Clear it before replacing its DOM so a queued selectionchange cannot
    // move the new document's cursor to the old selection.
    const selection = this.view.dom.ownerDocument.getSelection()
    if (selection && this.view.contentDOM.contains(selection.anchorNode)) selection.removeAllRanges()
    this.view.setState(
      EditorState.create({
        doc: text,
        extensions: [
          readOnlyCode(ext, this.jump),
          foldGutter(),
          keymap.of([...searchKeymap, ...foldKeymap, ...defaultKeymap]),
          EditorView.updateListener.of((u) => {
            if (u.selectionSet) this.position()
          }),
        ],
      }),
    )
    this.view.scrollDOM.scrollTop = 0
    this.view.scrollDOM.scrollLeft = 0
    this.goto(line)
  }
  goto(n: number) {
    selectLine(this.view, n)
    this.position()
  }
  position() {
    const s = this.view.state,
      p = s.selection.main.head,
      l = s.doc.lineAt(p)
    this.move(l.number, p - l.from + 1)
  }
  readingLine(cursor: number) {
    const v = this.view
    const { scrollTop, clientHeight } = v.scrollDOM
    if (!clientHeight || cursor < 1 || cursor > v.state.doc.lines) return cursor
    const active = v.lineBlockAt(v.state.doc.line(cursor).from)
    if (active.bottom >= scrollTop && active.top <= scrollTop + clientHeight) return cursor
    const block = v.lineBlockAtHeight(scrollTop + clientHeight / 2)
    return v.state.doc.lineAt(block.from).number
  }
}
export function identifier(view: EditorView) {
  const s = view.state,
    sel = s.selection.main
  const range = sel.empty ? s.wordAt(sel.head) : sel
  if (!range) return
  const name = s.sliceDoc(range.from, range.to)
  if (!/^[_\p{L}][_\p{L}\p{N}]*$/u.test(name)) return
  const line = s.doc.lineAt(range.from)
  return {
    name,
    line: line.number,
    col: new TextEncoder().encode(s.sliceDoc(line.from, range.from)).length + 1,
  }
}
