import { StateEffect, StateField } from '@codemirror/state'
import { Decoration, EditorView } from '@codemirror/view'

const mark = Decoration.line({ class: 'cm-commented' })
const marks = StateEffect.define<number[]>()
export const commentMarks = StateField.define({
  create: () => Decoration.none,
  update(previous, tr) {
    for (const effect of tr.effects) {
      if (effect.is(marks))
        return Decoration.set(
          effect.value.map((pos) => mark.range(pos)),
          true,
        )
    }
    return previous
  },
  provide: (f) => EditorView.decorations.from(f),
})

export function markLines(view: EditorView, positions: number[]) {
  if (positions.length || view.state.field(commentMarks).size)
    view.dispatch({ effects: marks.of([...new Set(positions)]) })
}
