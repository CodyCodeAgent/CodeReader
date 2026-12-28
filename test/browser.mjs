import { spawn, execFileSync } from 'node:child_process'
import { once } from 'node:events'
import { mkdirSync, mkdtempSync, writeFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import assert from 'node:assert/strict'
import { chromium } from 'playwright-core'
import { checkEditor } from './editor.mjs'

const hub = mkdtempSync(join(tmpdir(), 'reader-check-'))
const directory = join(hub, 'services', 'shop')
const other = join(hub, 'worktrees', '演示', 'services', 'shop')
mkdirSync(directory, { recursive: true })
mkdirSync(other, { recursive: true })
writeFileSync(join(directory, 'handler.go'), 'package shop\n\nfunc Start(){\n    Target()\n}\n')
writeFileSync(join(directory, 'worker.go'), 'package shop\n\nfunc Target() {}\n')
writeFileSync(join(other, 'handler.go'), 'package shop\n\nfunc LocalOnly() {}\n')
function git(...args) {
  execFileSync('git', args, { cwd: directory })
}
git('init', '-q')
mkdirSync(join(directory, 'bulk'))
mkdirSync(join(directory, 'more'))
writeFileSync(join(directory, 'more', 'hello.go'), 'package more\n')
for (let i = 0; i < 80; i++) writeFileSync(join(directory, 'bulk', 'row' + i + '.go'), 'package bulk\n')
git('add', '.')
git(
  '-c',
  'user.name=Reader',
  '-c',
  'user.email=reader@example.invalid',
  '-c',
  'commit.gpgsign=false',
  'commit',
  '-qm',
  'initial',
)
git('update-ref', 'refs/remotes/origin/stable', 'HEAD')
git('symbolic-ref', 'refs/remotes/origin/HEAD', 'refs/remotes/origin/stable')
writeFileSync(join(directory, 'branch.thrift'), 'struct Example {\n}\n')
git('add', '.')
git(
  '-c',
  'user.name=Reader',
  '-c',
  'user.email=reader@example.invalid',
  '-c',
  'commit.gpgsign=false',
  'commit',
  '-qm',
  'change',
)
writeFileSync(join(directory, 'new.go'), 'package shop\n\nfunc Added() {}\n')
const sibling = join(hub, 'services', 'web')
execFileSync('git', ['clone', '-q', directory, sibling])
writeFileSync(join(sibling, 'new.go'), 'package web\n\nfunc WebOnly() {}\n')
const server = spawn('./code-reader', ['-root', hub, '-port', '0'], {
  env: { ...process.env, XDG_CACHE_HOME: join(hub, 'cache') },
})
let browser
try {
  const [data] = await once(server.stderr, 'data')
  const url = data.toString().match(/http:\/\/127\.0\.0\.1:\d+/)?.[0]
  assert.ok(url, data.toString())
  browser = await chromium.launch({ executablePath: process.env.CHROME_BIN || '/usr/bin/google-chrome' })
  const page = await browser.newPage()
  const errors = []
  page.on('pageerror', (e) => errors.push(String(e)))
  page.setDefaultTimeout(5000)
  const requests = []
  page.on('request', (req) => {
    const path = new URL(req.url()).pathname
    if (path.startsWith('/api/')) requests.push(path)
  })
  await page.goto(url)
  await page.locator('#pickerHead').waitFor()
  await page.locator('#matches button').filter({ hasText: 'services' }).waitFor()
  await page.keyboard.press('Escape')
  await page.keyboard.press('Control+k')
  assert.deepEqual(requests, ['/api/workspace'])
  await page.locator('dialog input').fill('service')
  await page.locator('#matches mark').waitFor()
  assert.deepEqual(requests, ['/api/workspace'])
  await page.locator('#matches button').filter({ hasText: 'services' }).click()
  await page.waitForURL((url) => url.searchParams.get('ws') === 'services')
  await checkEditor(page)
  console.log('OK editor')
  if (!process.env.EDITOR_ONLY) {
    const { checkNavigation } = await import('./navigation.mjs')
    await checkNavigation(page)
    console.log('OK navigation')
  }
  assert.deepEqual(errors, [])
} finally {
  server.kill()
  await browser?.close()
  rmSync(hub, { recursive: true, force: true })
}
