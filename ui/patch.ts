const hunk = /^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@/

// Headers jump to the first changed block. A deletion points at the
// nearest surviving line, since the original text is gone.
export function sourceLine(patch: string, cursor: number) {
  let line = 0,
    inHunk = false
  const lines = patch.split('\n')
  for (let i = 0; i < lines.length; i++) {
    const text = lines[i]
    const match = hunk.exec(text)
    if (match) {
      line = Number(match[3])
      inHunk = true
    }
    if (!inHunk) continue
    if (i + 1 >= cursor) break
    if (text.startsWith('+') || text.startsWith(' ')) line++
  }
  return Math.max(1, line)
}

// A branch patch targets HEAD. Adjust for edits made since that commit
// before opening the version currently on disk.
export function workingLine(localPatch: string, headLine: number) {
  let offset = 0
  const lines = localPatch.split('\n')
  for (const [index, text] of lines.entries()) {
    const match = hunk.exec(text)
    if (!match) continue
    const start = Number(match[1]),
      count = Number(match[2] ?? 1)
    const next = Number(match[3]),
      added = Number(match[4] ?? 1)
    if (headLine < start || (!count && headLine === start)) break
    if (headLine < start + count) {
      // Walk context inside this hunk to account for insertions above
      // the target and replacements at the cursor.
      let oldLine = start,
        newLine = next
      for (let i = index + 1; i < lines.length; i++) {
        const row = lines[i]
        if (row.startsWith('+')) {
          newLine++
          continue
        }
        if (row.startsWith('\\')) continue
        if (oldLine === headLine) return Math.max(1, newLine)
        if (row.startsWith(' ')) newLine++
        oldLine++
      }
    }
    offset += added - count
  }
  return Math.max(1, headLine + offset)
}

// Links, history and the outline use unified patch line numbers. A split
// selection may also refer to a line in expanded, unchanged context.
export type Side = 'a' | 'b'
export function patchIndex(patch: string) {
  const rows: { line: number; a: number; b: number; kind: string; count: number }[] = []
  const changes: { line: number; source: number }[] = []
  let a = 0,
    b = 0,
    added = 0,
    removed = 0
  const lines = patch.split('\n')
  for (let i = 0; i < lines.length; i++) {
    const text = lines[i]
    const header = hunk.exec(text)
    if (header) {
      a = Number(header[1])
      b = Number(header[3])
      continue
    }
    const kind = text[0]
    if ((!a && !b) || !['+', '-', ' '].includes(kind)) continue
    // Git combines nearby edits into the same hunk. Keep separate stops
    // for F7 whenever at least one unchanged line separates two edits.
    const last = rows.at(-1)
    if (kind !== ' ' && (!last || last.kind === ' ' || last.line + last.count !== i + 1)) {
      changes.push({ line: i + 1, source: Math.max(1, b) })
    }
    if (kind === '+') added++
    if (kind === '-') removed++
    if (!last || last.kind !== kind || last.line + last.count !== i + 1)
      rows.push({ line: i + 1, a, b, kind, count: 1 })
    else last.count++
    if (kind !== '+') a++
    if (kind !== '-') b++
  }
  return {
    changes,
    added,
    removed,
    location(line: number): [Side, number] {
      // Starting from a hunk header, land on its first edit.
      const row = rows.findLast((r) => r.line <= line)
      const target =
        !row || lines[line - 1]?.startsWith('@@')
          ? (rows.find((r) => r.line >= line && r.kind !== ' ') ?? row)
          : row
      if (!target) return ['b', 1]
      const side = target.kind === '-' ? 'a' : 'b'
      return [side, target[side] + Math.min(target.count - 1, Math.max(0, line - target.line))]
    },
    // Unified line numbers include metadata and both versions. Accept only
    // a continuous range that exists on a single side of one hunk.
    selection(first: number, last: number) {
      const start = rows.findIndex((r) => r.line <= first && first < r.line + r.count)
      if (start < 0) return
      let side: Side | undefined
      let next = first
      for (let i = start; next <= last; i++) {
        const row = rows[i]
        if (!row || row.line > next) return
        if (row.kind !== ' ') {
          const s = row.kind === '-' ? 'a' : 'b'
          if (side && side !== s) return
          side = s
        }
        next = row.line + row.count
      }
      side ??= 'b'
      const startLine = rows[start][side] + first - rows[start].line
      return { side, startLine, endLine: startLine + last - first }
    },
    patchLine(side: Side, n: number) {
      const row = rows.findLast((r) => r[side] <= n && r.kind !== (side === 'a' ? '+' : '-'))
      if (!row) return 1
      return row.line + Math.min(n - row[side], row.count - 1)
    },
  }
}
