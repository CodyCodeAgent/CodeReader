import { spawn, execFileSync } from 'node:child_process'
import { once } from 'node:events'
import { mkdirSync, mkdtempSync, unlinkSync, writeFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import assert from 'node:assert/strict'
import { chromium } from 'playwright-core'
import { checkEditor } from './editor.mjs'

const hub = mkdtempSync(join(tmpdir(), 'reader-check-'))
const projects = join(hub, 'projects')
const project = join(projects, 'suite')
const directory = join(project, 'services', 'shop')
const other = join(project, 'worktrees', '演示', 'services', 'shop')
mkdirSync(directory, { recursive: true })
mkdirSync(other, { recursive: true })
writeFileSync(join(directory, 'handler.go'), 'package shop\n\nfunc Start(){\n    Target()\n}\n')
writeFileSync(join(directory, 'worker.go'), 'package shop\n\nfunc Target() {}\n')
writeFileSync(join(other, 'handler.go'), 'package shop\n\nfunc LocalOnly() {}\n')
function git(...args) {
  execFileSync('git', args, { cwd: directory })
}
git('init', '-q')
const modCache = join(hub, 'modules')
mkdirSync(join(modCache, 'example.org/tool@v1.2.0'), { recursive: true })
writeFileSync(join(modCache, 'example.org/tool@v1.2.0', 'lib.go'), 'package tool\nfunc Read() {}\n')
writeFileSync(join(directory, 'go.mod'), 'module example.org/shop\nrequire example.org/tool v1.2.0\n')
mkdirSync(join(directory, 'kitex_gen', 'api'), { recursive: true })
writeFileSync(join(directory, 'kitex_gen', 'api', 'messages.go'), 'package api\ntype Reply struct{}\n')
writeFileSync(
  join(directory, 'jump.go'),
  'package shop\nimport client "example.org/tool"\nfunc call() { client.Read() }\n',
)
mkdirSync(join(directory, 'bulk'))
mkdirSync(join(directory, 'more'))
writeFileSync(join(directory, 'more', 'hello.go'), 'package more\n')
for (let i = 0; i < 80; i++) writeFileSync(join(directory, 'bulk', 'row' + i + '.go'), 'package bulk\n')
const config = Array.from({ length: 160 }, (_, i) => `export const setting${i} = ${i}`)
writeFileSync(join(directory, 'config.ts'), config.join('\n'))
mkdirSync(join(directory, 'src/legacy'), { recursive: true })
writeFileSync(join(directory, 'src/legacy/gone.go'), 'package legacy\n')
writeFileSync(
  join(directory, 'runner.go'),
  'package shop\ntype Runner struct{}\nfunc (r Runner) Execute() {}\nfunc run(r Runner) { r.Execute() }\nfunc recurse() { recurse() }\n',
)
writeFileSync(join(directory, 'removed.ts'), 'const obsolete = true\n')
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
writeFileSync(
  join(directory, 'jump.go'),
  'package shop\nimport client "example.org/shop/kitex_gen/api"\nvar reply client.Reply\n',
)
config[30] = 'export const setting30 = 999'
config[120] = 'export const setting120 = 777'
config[123] = 'export const setting123 = 555'
config.splice(31, 0, 'export const extra = true')
writeFileSync(join(directory, 'config.ts'), config.join('\n'))
unlinkSync(join(directory, 'removed.ts'))
unlinkSync(join(directory, 'src/legacy/gone.go'))
for (const name of ['order', 'payment']) {
  mkdirSync(join(directory, 'src/domain', name), { recursive: true })
  writeFileSync(join(directory, 'src/domain', name, 'item.go'), 'package ' + name + '\n')
}
const docs = join(directory, 'docs/specs/example')
mkdirSync(docs, { recursive: true })
writeFileSync(join(docs, 'PLAN.md'), 'first\nsecond\n')
writeFileSync(join(docs, 'SPEC.md'), 'example\n')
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
writeFileSync(join(directory, 'config.ts'), '// draft\n' + config.join('\n'))
writeFileSync(join(directory, 'branch.thrift'), '// local header\nstruct Example {\n}\n')
writeFileSync(join(directory, 'new.go'), 'package shop\n\nfunc Added() {}\n')
writeFileSync(join(docs, 'PLAN.md'), 'first\nnew\n')
writeFileSync(join(docs, 'local.md'), 'local')
const sibling = join(project, 'services', 'web')
execFileSync('git', ['clone', '-q', directory, sibling])
writeFileSync(join(sibling, 'new.go'), 'package web\n\nfunc WebOnly() {}\n')
mkdirSync(join(projects, 'examples', 'site'), { recursive: true })
writeFileSync(join(projects, 'examples', 'site', 'main.go'), 'package sample\nfunc Independent() {}')
const server = spawn('./code-reader', ['-root', projects, '-layout', 'manual', '-port', '0'], {
  env: {
    ...process.env,
    GOMODCACHE: modCache,
    XDG_CONFIG_HOME: join(hub, 'config'),
    XDG_CACHE_HOME: join(hub, 'cache'),
  },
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
  await page.locator('#matches .note').waitFor()
  await page.keyboard.press('Escape')
  await page.keyboard.press('Control+k')
  assert.deepEqual(requests, ['/api/workspace'])
  await page.locator('.new-space').click()
  await page.locator('#folderFilter').fill('sui')
  const dir = page.locator('#directories button[title="suite"]')
  await dir.waitFor()
  assert.equal(await page.locator('#directories button').count(), 1)
  await dir.click()
  await page.locator('#dirPath').filter({ hasText: '/suite' }).waitFor()
  assert.equal(await page.locator('#spaceName').inputValue(), 'suite')
  await page.locator('#spaceName').fill('My project')
  await page.locator('#saveSpace').click()
  await page.waitForURL((url) => url.searchParams.get('ws') === 'My project')
  await page.locator('#scope').waitFor()
  assert.equal(await page.locator('#space span').innerText(), 'My project')
  assert.match(await page.locator('#scope span').innerText(), /services/)
  await page.locator('#space').click()
  await page.locator('#matches .result').waitFor()
  assert.equal(await page.locator('#matches .result').count(), 1)
  assert.doesNotMatch(await page.locator('#matches').innerText(), /演示/)
  await page.keyboard.press('Escape')
  await checkEditor(page)
  console.log('OK editor')
  if (!process.env.EDITOR_ONLY) {
    const { checkNavigation } = await import('./navigation.mjs')
    await checkNavigation(page)
    console.log('OK navigation')
    const { checkJumps } = await import('./jumps.mjs')
    await checkJumps(page)
    console.log('OK generated and dependency navigation')
  }
  // A session can expire while a modal is open. The login actions must
  // remain clickable and reconnecting must preserve the requested line.
  const deepLink = url + '/?ws=My+project&repo=shop&path=handler.go&line=3'
  await page.goto(deepLink)
  const line = page.locator('.cm-activeLine').filter({ hasText: 'func Start' })
  await line.waitFor()
  const loginRequired = (route) =>
    route.fulfill({
      status: 401,
      headers: { 'X-Reader-Login-Port': '3030' },
    })
  await page.route('**/api/workspace*', loginRequired)
  await page.locator('#space').click()
  const login = page.locator('#workbenchLogin')
  await login.waitFor()
  assert.equal(await login.getAttribute('href'), 'http://127.0.0.1:3030/')
  await page.unroute('**/api/workspace*', loginRequired)
  await page.locator('#retryLogin').click()
  await line.waitFor()
  assert.equal(new URL(page.url()).searchParams.get('line'), '3')
  console.log('OK login and resume')
  const { checkHistory } = await import('./history.mjs')
  await checkHistory(page, url)
  console.log('OK Mac shortcuts and navigation history')
  const { checkComments } = await import('./comments.mjs')
  await checkComments(page, url)
  console.log('OK comments and AI query')
  const { checkReview } = await import('./review.mjs')
  await checkReview(page, url)
  console.log('OK declaration callers and change folders')
  assert.deepEqual(errors, [])
} finally {
  server.kill()
  await browser?.close()
  rmSync(hub, { recursive: true, force: true })
}
