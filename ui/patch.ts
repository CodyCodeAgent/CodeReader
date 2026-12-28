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
