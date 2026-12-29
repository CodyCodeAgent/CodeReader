import { defaultKeymap } from '@codemirror/commands'
import { MergeView } from '@codemirror/merge'
import { searchKeymap } from '@codemirror/search'
import { EditorState } from '@codemirror/state'
import { EditorView, keymap } from '@codemirror/view'
import { readOnlyCode, selectLine } from './editor'
import { type patchIndex, workingLine, type Side } from './patch'

export interface Pair {
  Before: string
  After: string
  Base: string
}

export class SplitDiff {
  private merge: MergeView
  private side: Side = 'b'

  constructor(
    host: HTMLElement,
    private patch: string,
    private index: ReturnType<typeof patchIndex>,
    pair: Pair,
    ext: string,
    private moved: (line: number, col: number, at: string) => void,
    scroll: () => void,
    jump: () => void,
  ) {
    const pane = (side: Side, doc: string) => ({
      doc,
      extensions: [
        readOnlyCode(ext, jump),
        EditorView.lineWrapping,
        EditorState.phrases.of({ '$ unchanged lines': '展开 $ 行未改动代码' }),
        keymap.of([...searchKeymap, ...defaultKeymap]),
        EditorView.updateListener.of((update) => {
          if (update.selectionSet) {
            this.side = side
            const pos = update.state.selection.main.head
            const line = update.state.doc.lineAt(pos)
            this.moved(this.index.patchLine(side, line.number), pos - line.from + 1, side + line.number)
          }
        }),
      ],
    })
    this.merge = new MergeView({
      a: pane('a', pair.Before),
      b: pane('b', pair.After),
      parent: host,
      collapseUnchanged: { margin: 4, minSize: 6 },
      diffConfig: { scanLimit: 500, timeout: 100 },
    })
    const hostView = this.merge.dom
    hostView.classList.toggle('one-sided', !this.index.added || !this.index.removed)
    hostView.addEventListener('scroll', scroll, { passive: true })
    // When expanding above a change, keep the code immediately below
    // the fold in place, even if thousands of lines become visible.
    hostView.addEventListener(
      'click',
      (e) => {
        const node = e.target
        if (!(node instanceof HTMLElement) || !node.classList.contains('cm-collapsedLines')) return
        const bounds = hostView.getBoundingClientRect()
        const bottom = node.getBoundingClientRect().bottom
        if (bottom > bounds.top + bounds.height / 2) return
        const view = node.closest('.cm-merge-a') ? this.merge.a : this.merge.b
        const block = view.lineBlockAtHeight(bottom + 1 - view.documentTop)
        queueMicrotask(() => {
          if (!hostView.isConnected) return
          view.dispatch({
            effects: EditorView.scrollIntoView(block.from, { y: 'start', yMargin: bottom - bounds.top }),
          })
        })
      },
      true,
    )
    const labels = host.querySelectorAll('#versions > div')
    const names = pair.Base
      ? [pair.Base + ' · 共同祖先', 'HEAD · 分支提交']
      : ['HEAD · 最新提交', '工作区 · 本地文件']
    const header = patch.slice(0, patch.indexOf('\n@@ -'))
    if (/^--- \/dev\/null$/m.test(header)) names[0] = '新增文件'
    if (/^\+\+\+ \/dev\/null$/m.test(header)) names[1] = '文件已删除'
    labels.forEach((label, i) => {
      label.querySelector('span')!.textContent = names[i]
      label.querySelector('small')!.textContent = i ? '+' + this.index.added : '−' + this.index.removed
    })
  }

  get selectedSide() {
    return this.side
  }

  pane(side: Side) {
    return this.merge[side]
  }

  get view() {
    return this.merge[this.side]
  }

  goto(line: number, at?: string) {
    const [side, n] =
      at && /^[ab]\d+$/.test(at) ? ([at[0] as Side, Number(at.slice(1))] as const) : this.index.location(line)
    this.side = side
    // A saved position may be inside a previously expanded section.
    if (at && this.index.location(line).join('') !== at) this.expand()
    selectLine(this.view, n)
  }

  expand() {
    this.merge.reconfigure({ collapseUnchanged: undefined })
  }

  sourceLine() {
    const v = this.view
    const n = v.state.doc.lineAt(v.state.selection.main.head).number
    return this.side === 'a' ? workingLine(this.patch, n) : n
  }

  readingPosition() {
    const v = this.view
    const rect = this.merge.dom.getBoundingClientRect()
    const active = v.lineBlockAt(v.state.selection.main.head)
    const top = rect.top - v.documentTop
    const block =
      active.bottom < top || active.top > top + rect.height
        ? v.lineBlockAtHeight(top + rect.height / 2)
        : active
    const n = v.state.doc.lineAt(block.from).number
    return { line: this.index.patchLine(this.side, n), at: this.side + n }
  }

  destroy() {
    this.merge.destroy()
  }
}
