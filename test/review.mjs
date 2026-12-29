import assert from 'node:assert/strict'
import { clickWord } from './jumps.mjs'

export async function checkReview(page, url) {
  const project = url + '/?ws=My+project&repo=shop&path='
  await page.goto(project + 'runner.go&line=3')
  const declaration = page.locator('.cm-activeLine').filter({ hasText: 'func (r Runner) Execute' })
  await declaration.waitFor()
  await clickWord(declaration, 'Execute', 'Meta')
  const results = page.locator('#matches .result')
  await results.first().waitFor()
  assert.equal(await page.locator('#options .mode.on').innerText(), '调用点')
  assert.equal(await results.count(), 1)
  assert.match(await results.innerText(), /r\.Execute\(\)/)
  await results.click()
  await page.locator('.cm-activeLine').filter({ hasText: 'r.Execute()' }).waitFor()
  await page.keyboard.press('Meta+ArrowLeft')
  await declaration.waitFor()

  const recursion = page.locator('.cm-line').filter({ hasText: 'func recurse' })
  const lookup = page.waitForRequest((r) => new URL(r.url()).pathname === '/api/search')
  await clickWord(recursion, 'recurse() }', 'Meta')
  assert.equal(new URL((await lookup).url()).searchParams.get('mode'), 'definition')
  await page.locator('#definition[aria-busy]').waitFor({ state: 'hidden' })

  // The search dialog should stay open even when no callers exist.
  await page.goto(project + 'handler.go&line=3')
  await clickWord(page.locator('.cm-activeLine').filter({ hasText: 'func Start' }), 'Start', '')
  await page.keyboard.press('F12')
  await page.locator('#matches .note').filter({ hasText: '没有匹配' }).waitFor()
  assert.equal(await page.locator('#query input').inputValue(), 'Start')
  await page.keyboard.press('Escape')

  // In the other direction a unique definition jumps without opening the dialog.
  await page.evaluate(() => {
    window.dialogOpened = false
    new MutationObserver(() => {
      window.dialogOpened = true
    }).observe(document.querySelector('dialog'), { attributeFilter: ['open'] })
  })
  const target = page.locator('#editor .cm-line').filter({ hasText: 'Target()' })
  const search = '**/api/search?*'
  await page.route(search, async (route) => {
    await new Promise((resolve) => setTimeout(resolve, 350))
    await route.continue()
  })
  await clickWord(target, 'Target')
  await page.locator('#definition[aria-busy]').waitFor()
  await page.keyboard.press('Escape')
  await page.locator('#definition[aria-busy]').waitFor({ state: 'hidden' })
  await clickWord(target, 'Target')
  await page.locator('.cm-activeLine').filter({ hasText: 'func Target' }).waitFor()
  assert.equal(await page.evaluate(() => window.dialogOpened), false)
  await page.unroute(search)

  // Missing definitions must show feedback, not silently disappear.
  await clickWord(page.locator('#editor .cm-line').filter({ hasText: 'package shop' }), 'shop')
  await page.locator('#matches .note').filter({ hasText: '未找到' }).waitFor()
  await page.keyboard.press('Escape')

  assert.ok(await page.locator('#changeActions').isHidden())
  await page.locator('#changes').click()
  const branch = page.locator('.change-group[data-view=branch]')
  const local = page.locator('.change-group[data-view=local]')
  const dir = (group, path) => group.locator(`[data-dir="${path}"] > summary`)
  const src = dir(branch, 'src')
  await src.waitFor()
  assert.equal(await src.locator('.count').innerText(), '3')
  assert.equal(await src.locator('.added').innerText(), '+2')
  assert.equal(await src.locator('.removed').innerText(), '−1')
  assert.equal(await branch.locator('.change-dir[open]').count(), 0)
  const docs = 'docs/specs/example'
  const header = dir(branch, docs)
  assert.equal(await header.locator('.label').innerText(), docs)
  assert.equal(await header.locator('.added').innerText(), '+3')
  assert.equal(await dir(local, docs).locator('.added').innerText(), '+2')
  assert.equal(await dir(local, docs).locator('.removed').innerText(), '−1')
  await header.click()
  assert.equal(await branch.locator('.change-name').filter({ hasText: 'PLAN.md' }).innerText(), 'PLAN.md')
  assert.ok(await local.locator('[data-file$="PLAN.md"]').isHidden())
  await src.click()
  await dir(branch, 'src/legacy').click()
  const deleted = branch.locator('[data-file="src/legacy/gone.go"]')
  assert.equal(await deleted.getAttribute('data-status'), 'D')
  await deleted.click()
  await page.locator('#editor .cm-line').filter({ hasText: 'package legacy' }).waitFor()
  await page.locator('#expandChanges').click()
  assert.equal(await branch.locator('.change-name:visible').filter({ hasText: 'item.go' }).count(), 2)
  const file = 'src/domain/payment/item.go'
  await branch.locator(`[data-file="${file}"]`).click()
  await page.locator('#editor .cm-line').filter({ hasText: 'package payment' }).waitFor()
  assert.equal(new URL(page.url()).searchParams.get('path'), file)
  await page.reload()
  await branch.locator('.change.active').waitFor()
  assert.equal(await branch.locator('.change.active').getAttribute('data-file'), file)
  assert.ok(await branch.locator('[data-file="src/domain/order/item.go"]').isHidden())
  await page.locator('.review-scope button').last().click()
  await page.locator('.review-repo .change[data-repo=web]').first().waitFor()
  assert.equal(await page.locator('.review-repo').count(), 2)
  await page.locator('#collapseChanges').click()
  assert.equal(await page.locator('#tree details[data-change-node][open]').count(), 0)
  await page.locator('#expandChanges').click()
  assert.equal(await page.locator('#tree details[data-change-node]:not([open])').count(), 0)
  assert.equal(await page.locator('#tree .target[open]').count(), 0)
}
