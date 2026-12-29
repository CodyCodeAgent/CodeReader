import assert from 'node:assert/strict'

export async function clickWord(line, token, modifier = 'Control') {
  const page = line.page()
  // A word can span several highlight nodes in a diff.
  const point = await line.evaluate((node, token) => {
    let offset = node.textContent.indexOf(token) + 1
    const iter = document.createTreeWalker(node, NodeFilter.SHOW_TEXT)
    for (let part = iter.nextNode(); part; part = iter.nextNode()) {
      if (offset < part.length) {
        const r = document.createRange()
        r.setStart(part, offset)
        r.setEnd(part, offset + 1)
        const rect = r.getBoundingClientRect()
        return { x: rect.x + rect.width / 2, y: rect.y + rect.height / 2 }
      }
      offset -= part.length
    }
  }, token)
  assert.ok(point)
  if (modifier) await page.keyboard.down(modifier)
  try {
    await page.mouse.click(point.x, point.y)
  } finally {
    if (modifier) await page.keyboard.up(modifier)
  }
}

export async function checkJumps(page) {
  const active = page.locator('#editor > .cm-editor .cm-activeLine')
  const params = () => new URL(page.url()).searchParams
  await page.goto(
    new URL('/?ws=My+project&repo=shop&path=jump.go&diff=branch&base=origin/stable', page.url()).href,
  )
  await page.locator('#diffTools').waitFor()
  await page.locator('#split').click()
  const before = page.locator('.cm-merge-a .cm-line').filter({ hasText: 'client.Read()' })
  const after = page.locator('.cm-merge-b .cm-line').filter({ hasText: 'client.Reply' })
  await clickWord(before, 'Read')
  await active.filter({ hasText: 'func Read()' }).waitFor()
  assert.equal(params().get('dep'), 'example.org/tool')
  assert.match(await page.locator('#crumb').innerText(), /example.org\/tool@v1.2.0/)
  await page.reload()
  await active.filter({ hasText: 'func Read()' }).waitFor()
  await page.goBack()
  await clickWord(after, 'Reply', '')
  await page.keyboard.press('F12')
  await active.filter({ hasText: 'type Reply struct' }).waitFor()
  assert.equal(params().get('path'), 'kitex_gen/api/messages.go')
  assert.equal(params().has('dep'), false)
  await page.goBack()
  await after.waitFor()
  await page.locator('#unified').click()
  await clickWord(page.locator('#editor .cm-line').filter({ hasText: '+var reply client.Reply' }), 'Reply')
  await active.filter({ hasText: 'type Reply struct' }).waitFor()
  assert.equal(params().get('line'), '2')
}
