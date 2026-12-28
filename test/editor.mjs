import assert from 'node:assert/strict'

export async function checkEditor(page) {
  const editor = page.locator('#editor .cm-content')
  const call = editor.locator('.cm-line').filter({ hasText: 'Target()' }).first()
  await call.waitFor()
  assert.equal(await editor.evaluate((node) => node.isContentEditable), false)
  const original = await editor.innerText()
  await editor.focus()
  await page.keyboard.type('readOnly')
  assert.equal(await editor.innerText(), original)
  await editor
    .locator('.cm-line span')
    .filter({ hasText: /^func$/ })
    .first()
    .waitFor()

  // Use the rendered word bounds so the click works with different fonts and gutters.
  const point = await call.evaluate((line) => {
    const range = document.createRange()
    range.selectNodeContents(line)
    const rect = range.getBoundingClientRect()
    return { x: rect.left + rect.width / 2, y: rect.top + rect.height / 2 }
  })
  await page.keyboard.down('Control')
  try {
    await page.mouse.click(point.x, point.y)
  } finally {
    await page.keyboard.up('Control')
  }

  await page.waitForURL((url) => url.searchParams.get('path') === 'worker.go')
  await page.locator('.cm-activeLine').filter({ hasText: 'func Target()' }).waitFor()
  assert.equal(new URL(page.url()).searchParams.get('line'), '3')
  assert.equal(await page.locator('#position').innerText(), '行 3，列 1')
}
