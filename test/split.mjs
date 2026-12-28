import assert from 'node:assert/strict'

export async function checkSplit(page) {
  const local = (file) => page.locator(`.change[data-file="${file}"][data-base=""]`)
  const branch = (file) => page.locator(`.change[data-file="${file}"][data-base="origin/stable"]`)
  const left = page.locator('.cm-merge-a')
  const right = page.locator('.cm-merge-b')
  const versions = page.locator('#versions')
  const line = (pane, text) => pane.locator('.cm-line').filter({ hasText: text })
  const at = async (side, n) =>
    page
      .locator('#position')
      .filter({ hasText: `${side} · 行 ${n}，` })
      .waitFor()
  const active = page.locator('#editor > .cm-editor .cm-activeLine')
  const params = () => new URL(page.url()).searchParams

  await branch('config.ts').click()
  await versions.filter({ hasText: 'origin/stable' }).waitFor()
  assert.equal(await page.locator('#split').getAttribute('aria-pressed'), 'true')
  assert.equal(await page.locator('#chunkNumber').innerText(), '1 / 3')
  assert.equal(await page.locator('.cm-mergeView [contenteditable="true"]').count(), 0)
  assert.equal(await page.evaluate(() => document.documentElement.scrollHeight), page.viewportSize().height)
  const oldLine = line(left, 'setting30 = 30')
  const newLine = line(right, 'setting30 = 999')
  await oldLine.locator('.cm-changedText').waitFor()
  await newLine.locator('.cm-changedText').waitFor()
  assert.equal(await left.locator('.cm-line').filter({ hasText: 'const extra' }).count(), 0)
  await line(right, 'const extra').waitFor()
  const y = async (el) => (await el.boundingBox()).y
  await page.waitForFunction(() => {
    const lines = ['a', 'b'].map((side) =>
      Array.from(document.querySelectorAll('.cm-merge-' + side + ' .cm-line')).find((e) =>
        e.textContent.includes('setting31 ='),
      ),
    )
    return (
      lines.every(Boolean) &&
      Math.abs(lines[0].getBoundingClientRect().y - lines[1].getBoundingClientRect().y) < 2
    )
  })
  const top = await y(newLine)
  await right.locator('.cm-collapsedLines').first().click()
  await page.waitForFunction(() => document.querySelector('.cm-mergeView').scrollTop > 0)
  assert.ok(Math.abs((await y(newLine)) - top) < 30)
  await page.keyboard.press('F7')
  await at('左', 121)
  assert.equal(await page.locator('#chunkNumber').innerText(), '2 / 3')
  // The last two edits belong to a single Git hunk.
  await page.locator('#later').click()
  await at('左', 124)
  await page.locator('#earlier').click()
  await at('左', 121)
  await page.keyboard.press('Shift+F7')
  await at('左', 31)
  await newLine.click()
  await at('右', 31)
  await page.locator('#unified').click()
  await active.filter({ hasText: '+export const setting30 = 999' }).waitFor()
  await page.locator('#split').click()
  await at('右', 31)
  await page.locator('#source').click()
  await page.waitForURL((url) => !url.searchParams.has('diff'))
  await active.filter({ hasText: 'setting30 = 999' }).waitFor()
  assert.equal(params().get('line'), '32')
  await page.goBack()
  await at('右', 31)
  assert.equal(params().get('at'), 'b31')
  await page.locator('#outlineToggle').click()
  await page.locator('#symbols .symbol').nth(1).click()
  await at('左', 121)
  await page.reload()
  await at('左', 121)
  await local('config.ts').click()
  await versions.filter({ hasText: '工作区' }).waitFor()
  await line(right, '// draft').waitFor()
  await branch('removed.ts').click()
  await line(left, 'const obsolete').waitFor()
  assert.ok(await page.locator('#source').isDisabled())
  await local('new.go').click()
  await line(right, 'func Added').waitFor()
  assert.ok(await page.locator('#source').isEnabled())
  await page.locator('#unified').click()
  await page.reload()
  await page.locator('#editor .cm-line').filter({ hasText: '+func Added' }).waitFor()
  assert.equal(await page.locator('#unified').getAttribute('aria-pressed'), 'true')
  assert.equal(await page.locator('.cm-mergeView').count(), 0)
  // Initial layout on a narrow screen, then switching to split on demand.
  await page.evaluate(() => localStorage.removeItem('code-reader.diffLayout'))
  await page.setViewportSize({ width: 700, height: 680 })
  await page.reload()
  await active.waitFor()
  assert.equal(await page.locator('#unified').getAttribute('aria-pressed'), 'true')
  await page.locator('#split').click()
  await line(right, 'func Added').waitFor()
  await page.setViewportSize({ width: 1280, height: 720 })
  await page.locator('#unified').click()
}
