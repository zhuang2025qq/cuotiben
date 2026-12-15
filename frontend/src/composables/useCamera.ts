import { ref, onMounted, onUnmounted } from 'vue'

export interface CameraError {
  type: 'NotAllowedError' | 'NotFoundError' | 'NotReadableError' | 'OverconstrainedError' | 'unknown'
  message: string
}

/**
 * 摄像头 composable：设备枚举（USB 优先）、预览、抓帧、释放。
 * 详见 docs/05-tech-architecture.md §5.5
 *
 * 镜像说明：不同摄像头（如 Mac 内置 FaceTime 本身镜像、多数 USB 文档摄像头不镜像）
 * 的镜像需求不一致，因此镜像状态按设备（deviceId）分别记忆，切换/重插设备时自动恢复
 * 各自的设置。旧版全局 key（camera-mirrored）作为无记录设备的回退默认，首次切换后迁移。
 */
const MIRROR_MAP_KEY = 'camera-mirrored-map'
const MIRROR_LEGACY_KEY = 'camera-mirrored'

function loadMirrorMap(): Record<string, boolean> {
  try {
    const raw = localStorage.getItem(MIRROR_MAP_KEY)
    if (raw) {
      const map = JSON.parse(raw) as Record<string, boolean>
      if (map && typeof map === 'object') return map
    }
  } catch {
    // 损坏数据忽略，走默认
  }
  return {}
}

/** 读取设备记忆的镜像状态：优先按设备 map，无记录回退旧版全局值，均无则 null（默认不镜像） */
function rememberedMirror(deviceId: string): boolean | null {
  const map = loadMirrorMap()
  if (deviceId && deviceId in map) return !!map[deviceId]
  const legacy = localStorage.getItem(MIRROR_LEGACY_KEY)
  return legacy === null ? null : legacy === '1'
}

export function useCamera() {
  const videoEl = ref<HTMLVideoElement | null>(null)
  const devices = ref<MediaDeviceInfo[]>([])
  const currentDeviceId = ref('')
  const streaming = ref(false)
  const error = ref<CameraError | null>(null)
  const mirrored = ref(false)

  let stream: MediaStream | null = null

  /**
   * 模板 ref 绑定函数：`:ref="cam.setVideoEl"`。
   * 注意：`ref="cam.videoEl"` 点路径字符串 ref 不会被 Vue 绑定到
   * setup 返回对象内嵌套的 ref 上（只匹配顶层标识符），
   * 必须用函数形式显式赋值。
   */
  function setVideoEl(el: unknown): void {
    videoEl.value = el instanceof HTMLVideoElement ? el : null
  }

  /** 切换镜像（预览与导出同时生效），按当前设备记忆 */
  function toggleMirror(): void {
    mirrored.value = !mirrored.value
    const id = currentDeviceId.value
    if (!id) return
    const map = loadMirrorMap()
    map[id] = mirrored.value
    try {
      localStorage.setItem(MIRROR_MAP_KEY, JSON.stringify(map))
      localStorage.removeItem(MIRROR_LEGACY_KEY) // 已迁移到按设备记忆
    } catch {
      // 隐私模式等写入失败：仅本次会话生效
    }
  }

  /** 枚举视频输入设备（需授权后才有 label） */
  async function enumerate(): Promise<void> {
    try {
      const all = await navigator.mediaDevices.enumerateDevices()
      devices.value = all.filter((d) => d.kind === 'videoinput')
    } catch {
      devices.value = []
    }
  }

  /** USB 摄像头优先选择 */
  function preferredDeviceId(): string {
    const usb = devices.value.find((d) => /usb|uvc/i.test(d.label))
    return usb?.deviceId || devices.value[0]?.deviceId || ''
  }

  /** 打开预览（默认 USB 优先） */
  async function start(deviceId?: string): Promise<void> {
    stop()
    error.value = null
    if (!navigator.mediaDevices?.getUserMedia) {
      error.value = { type: 'unknown', message: '当前浏览器不支持摄像头（getUserMedia 不可用）' }
      return
    }
    try {
      // 先授权一次以获取设备 label
      if (devices.value.length === 0 || !devices.value.some((d) => d.label)) {
        stream = await navigator.mediaDevices.getUserMedia({ video: true })
        stream.getTracks().forEach((t) => t.stop())
        stream = null
        await enumerate()
      }
      const id = deviceId || preferredDeviceId()
      const constraints: MediaTrackConstraints = {
        width: { ideal: 1920 },
        height: { ideal: 1080 },
      }
      if (id) constraints.deviceId = { exact: id }
      try {
        stream = await navigator.mediaDevices.getUserMedia({ video: constraints })
      } catch (e) {
        // 指定设备或分辨率不可用：降级为默认设备重试（摄像头热拔插/老设备兼容）
        stream?.getTracks().forEach((t) => t.stop())
        if ((e as DOMException)?.name === 'OverconstrainedError') {
          stream = await navigator.mediaDevices.getUserMedia({ video: true })
        } else {
          throw e
        }
      }
      if (videoEl.value) {
        videoEl.value.srcObject = stream
        await videoEl.value.play().catch(() => undefined)
      }
      const track = stream.getVideoTracks()[0]
      currentDeviceId.value = track?.getSettings().deviceId || id
      // 恢复该设备记忆的镜像状态（不同摄像头镜像需求可能不一致）
      const remembered = rememberedMirror(currentDeviceId.value)
      if (remembered !== null) mirrored.value = remembered
      streaming.value = true
    } catch (e: unknown) {
      const err = e as DOMException
      const map: Record<string, CameraError> = {
        NotAllowedError: {
          type: 'NotAllowedError',
          message: '摄像头权限被拒绝。请点击地址栏摄像头图标允许，或改用「上传图片」。',
        },
        NotFoundError: { type: 'NotFoundError', message: '未检测到摄像头设备，请改用「上传图片」。' },
        NotReadableError: {
          type: 'NotReadableError',
          message: '摄像头被其它应用占用，请关闭后重试，或改用「上传图片」。',
        },
        OverconstrainedError: { type: 'OverconstrainedError', message: '摄像头不支持所需分辨率，请重试。' },
      }
      error.value = map[err?.name] || { type: 'unknown', message: `摄像头打开失败: ${err?.message || e}` }
      streaming.value = false
    }
  }

  /** 抓帧拍照，返回 JPEG Blob（mirrored 时水平翻转，与预览一致） */
  async function capture(): Promise<Blob | null> {
    const video = videoEl.value
    if (!video || !video.videoWidth) return null
    const canvas = document.createElement('canvas')
    canvas.width = video.videoWidth
    canvas.height = video.videoHeight
    const ctx = canvas.getContext('2d')
    if (!ctx) return null
    if (mirrored.value) {
      ctx.translate(canvas.width, 0)
      ctx.scale(-1, 1)
    }
    ctx.drawImage(video, 0, 0)
    // toBlob 是异步回调，必须用 Promise 等待
    return new Promise((resolve) => canvas.toBlob((b) => resolve(b), 'image/jpeg', 0.92))
  }

  /** 停止并释放摄像头 */
  function stop(): void {
    stream?.getTracks().forEach((t) => t.stop())
    stream = null
    if (videoEl.value) videoEl.value.srcObject = null
    streaming.value = false
  }

  function onDeviceChange(): void {
    enumerate()
  }

  onMounted(() => {
    navigator.mediaDevices?.addEventListener?.('devicechange', onDeviceChange)
  })

  onUnmounted(() => {
    navigator.mediaDevices?.removeEventListener?.('devicechange', onDeviceChange)
    stop()
  })

  return {
    videoEl,
    setVideoEl,
    devices,
    currentDeviceId,
    streaming,
    error,
    mirrored,
    enumerate,
    start,
    capture,
    stop,
    toggleMirror,
  }
}
