'use strict'
// AI错题本桌面壳（Electron）
// 职责：单实例 → 拉起 Go 后端子进程（-child，stdin 保活）→ 就绪后开窗加载
// 127.0.0.1 → 关窗后端优雅退出。摄像头权限在安全上下文（回环地址）下放行。

const { app, BrowserWindow, Menu, dialog, session, shell } = require('electron')
const { spawn } = require('node:child_process')
const path = require('node:path')
const fs = require('node:fs')

const APP_TITLE = 'AI错题本'
const READY_TIMEOUT_MS = 30000

let win = null
let server = null
let serverUrl = ''
let quitting = false
let readyTimer = null

// ---------- 单实例：二次双击聚焦已有窗口 ----------
const gotLock = app.requestSingleInstanceLock()
if (!gotLock) {
  app.quit()
} else {
  app.on('second-instance', () => {
    if (win) {
      if (win.isMinimized()) win.restore()
      win.focus()
    }
  })
  app.whenReady().then(boot)
}

// ---------- 后端可执行文件定位 ----------
// 打包后由 electron-builder 的 extraResources 放到 resources/ 下，
// 各平台文件名不同（Windows 带 .exe，macOS/Linux 无后缀）。
function serverBinName() {
  return process.platform === 'win32' ? 'cuotiben-server.exe' : 'cuotiben-server'
}

function serverBin() {
  if (process.env.CUOTIBEN_SERVER_BIN) return process.env.CUOTIBEN_SERVER_BIN
  const name = serverBinName()
  if (app.isPackaged) {
    return path.join(process.resourcesPath, name)
  }
  // 开发模式：desktop/bin/ 下按当前平台命名；同时兼容手动放入的 cuotiben-server(.exe)
  const candidates = [
    path.join(__dirname, 'bin', name),
    path.join(__dirname, 'bin', `cuotiben-${process.platform}-${process.arch}${process.platform === 'win32' ? '.exe' : ''}`),
  ]
  for (const p of candidates) {
    if (fs.existsSync(p)) return p
  }
  return candidates[0]
}

// 配置文件路径与 Go 端 os.UserConfigDir() 一致：
// Windows %APPDATA%\cuotiben\config.yaml；macOS ~/Library/Application Support/cuotiben/config.yaml；
// Linux $XDG_CONFIG_HOME/cuotiben/config.yaml 或 ~/.config/cuotiben/config.yaml
function configPath() {
  return path.join(app.getPath('appData'), 'cuotiben', 'config.yaml')
}

function logPath() {
  return path.join(app.getPath('appData'), 'cuotiben', 'logs')
}

// ---------- 拉起后端 ----------
function boot() {
  const bin = serverBin()
  if (!fs.existsSync(bin)) {
    const buildHint = process.platform === 'win32'
      ? 'make build-windows'
      : `make build-desktop-${process.platform === 'darwin' ? 'mac' : 'linux'}`
    fatal(`未找到后端程序：\n${bin}\n\n请先在项目根目录执行：\n${buildHint}`)
    return
  }
  server = spawn(bin, ['-child', '-config', configPath()], {
    stdio: ['pipe', 'pipe', 'pipe'],
    windowsHide: true,
  })

  let out = ''
  server.stdout.on('data', (chunk) => {
    out += chunk.toString()
    if (!serverUrl) {
      const m = out.match(/^CUOTIBEN_READY (http:\/\/127\.0\.0\.1:\d+)\s*$/m)
      if (m) {
        serverUrl = m[1]
        clearTimeout(readyTimer)
        openWindow()
      }
    }
  })
  server.stderr.on('data', (chunk) => {
    out += chunk.toString()
  })
  server.on('error', (err) => fatal(`后端启动失败：${err.message}`))
  server.on('exit', (code) => {
    if (!quitting) fatal(`后端进程意外退出（code ${code}）\n\n最近输出：\n${out.slice(-600)}`)
  })

  readyTimer = setTimeout(() => {
    if (!serverUrl) {
      fatal(`后端 ${READY_TIMEOUT_MS / 1000} 秒内未就绪。\n\n最近输出：\n${out.slice(-600)}\n\n日志目录：\n${logPath()}`)
    }
  }, READY_TIMEOUT_MS)
}

// ---------- 主窗口 ----------
function openWindow() {
  // macOS 需要应用菜单才能使用复制/粘贴/退出等标准快捷键
  if (process.platform === 'darwin') {
    Menu.setApplicationMenu(Menu.buildFromTemplate([
      { role: 'appMenu' },
      { role: 'editMenu' },
      { role: 'windowMenu' },
    ]))
  }
  // 回环地址是安全上下文，摄像头可用；仅放行必要权限
  session.defaultSession.setPermissionRequestHandler((wc, permission, cb) => {
    cb(['media', 'notifications', 'fullscreen', 'pointerLock'].includes(permission))
  })

  win = new BrowserWindow({
    width: 1280,
    height: 860,
    minWidth: 960,
    minHeight: 600,
    title: APP_TITLE,
    icon: path.join(__dirname, 'build', 'icon.png'),
    autoHideMenuBar: true,
    show: false,
    backgroundColor: '#f5f7fa',
  })
  // 外部链接走系统默认浏览器，站内新窗口照常（setWindowOpenHandler 属于 webContents）
  win.webContents.setWindowOpenHandler(({ url }) => {
    if (/^https?:\/\//.test(url) && !url.startsWith('http://127.0.0.1')) {
      shell.openExternal(url)
      return { action: 'deny' }
    }
    return { action: 'allow' }
  })
  win.loadURL(serverUrl)
  win.once('ready-to-show', () => win.show())
  win.webContents.on('did-fail-load', (_e, code, desc, failedUrl) => {
    if (!quitting && failedUrl === serverUrl) {
      fatal(`页面加载失败（${code}）: ${desc}\n${failedUrl}`)
    }
  })
  win.on('closed', () => {
    win = null
    shutdown()
  })
}

// ---------- 优雅退出：关 stdin → Go 端检测 EOF 自杀；1.5s 兜底 kill ----------
function shutdown() {
  if (quitting) return
  quitting = true
  clearTimeout(readyTimer)
  if (server && !server.killed) {
    try { server.stdin.end() } catch {}
    setTimeout(() => {
      try { server.kill() } catch {}
    }, 1500)
  }
  app.quit()
}

app.on('before-quit', () => shutdown())
app.on('window-all-closed', () => shutdown())

// ---------- 致命错误 ----------
function fatal(msg) {
  clearTimeout(readyTimer)
  quitting = true
  dialog.showErrorBox(APP_TITLE, msg)
  if (server) {
    try { server.kill() } catch {}
  }
  app.quit()
}
