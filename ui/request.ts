// Login happens on the existing workbench. This page never asks for a
// password. Reloading the current URL preserves the file or diff deep link.
export async function readerRequest(url: string, init: RequestInit) {
  const response = await fetch(url, init)
  if (response.status === 401) {
    const port = Number(response.headers.get('X-Reader-Login-Port'))
    if (Number.isInteger(port) && port > 0 && port <= 65535) {
      const login = new URL('/', location.href)
      login.port = String(port)
      const link = document.querySelector<HTMLAnchorElement>('#workbenchLogin')!
      link.href = login.href
      link.onclick = () => {
        window.addEventListener('focus', () => location.reload(), { once: true })
      }
      document.querySelector<HTMLButtonElement>('#retryLogin')!.onclick = () => location.reload()
      document.body.classList.add('needs-login')
      document.querySelectorAll<HTMLDialogElement>('dialog[open]').forEach((dialog) => dialog.close())
      document.title = '登录 · Code Reader'
      link.focus()
    }
  }
  return response
}
