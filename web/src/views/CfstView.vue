<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { toast } from 'vue-sonner'
import {
  ArrowUpCircle,
  CircleAlert,
  CloudDownload,
  Download,
  ExternalLink,
  FileArchive,
  FileDown,
  FileText,
  Gauge,
  Info,
  Loader2,
  PackageCheck,
  RefreshCw,
  RotateCcw,
  Save,
  ScanSearch,
  Upload,
  X,
} from '@lucide/vue'
import { cfstApi } from '@/api'
import type { CfstCandidate, CfstRelease, CfstStatus, IPFile, IPFileKind } from '@/api'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Progress } from '@/components/ui/progress'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import EmptyState from '@/components/EmptyState.vue'
import InlineLink from '@/components/InlineLink.vue'
import FormItem from '@/components/FormItem.vue'
import MirrorPicker from '@/components/MirrorPicker.vue'
import PageHeader from '@/components/PageHeader.vue'
import ToneBadge from '@/components/ToneBadge.vue'
import { confirm } from '@/composables/useConfirm'
import { fmtTime, fromNow } from '@/utils/format'

const { t } = useI18n()
const status = ref<CfstStatus | null>(null)
const releases = ref<CfstRelease[]>([])
const releasesLoading = ref(false)
const releasesError = ref(false)
const installing = ref('')

async function loadStatus() {
  try {
    status.value = await cfstApi.status()
  } catch {
    /* 已提示 */
  }
}

async function loadReleases() {
  releasesLoading.value = true
  releasesError.value = false
  try {
    releases.value = (await cfstApi.releases()) ?? []
  } catch {
    releasesError.value = true
  } finally {
    releasesLoading.value = false
  }
}

// 后端正在安装（如启动时自动安装）时轮询状态；安装结束自动刷新默认 IP 段元数据
let poll: ReturnType<typeof setInterval> | undefined
watch(
  () => !!status.value?.installing && !installing.value,
  (on, prev) => {
    clearInterval(poll)
    if (on) poll = setInterval(loadStatus, 3000)
    else if (prev) refreshIPFilesAfterBinaryChange(true)
  },
)
onBeforeUnmount(() => clearInterval(poll))

const busy = computed(() => !!installing.value || !!status.value?.installing || upload.uploading || !!adopting.value)
const isCurrent = (tag: string) => !!status.value?.installed && status.value.version === tag
const releaseUrl = (tag: string) => `https://github.com/XIU2/CloudflareSpeedTest/releases/tag/${encodeURIComponent(tag)}`

/** 本平台可用的最新版本（按发布时间） */
const latest = computed(() =>
  releases.value
    .filter((r) => r.assetAvailable)
    .reduce<CfstRelease | undefined>((a, r) => (!a || r.publishedAt > a.publishedAt ? r : a), undefined),
)

function parseVersion(v: string): number[] | null {
  const m = /^v?(\d+)\.(\d+)(?:\.(\d+))?/.exec(v.trim())
  return m ? [Number(m[1]), Number(m[2]), Number(m[3] ?? 0)] : null
}

/** 已安装版本低于最新版时返回最新版；版本号无法识别时不提示 */
const upgrade = computed(() => {
  const s = status.value
  const l = latest.value
  if (!s?.installed || !l) return undefined
  const a = parseVersion(s.version)
  const b = parseVersion(l.tag)
  if (!a || !b) return undefined
  for (let i = 0; i < 3; i++) {
    if (a[i] !== b[i]) return a[i] < b[i] ? l : undefined
  }
  return undefined
})

async function install(version: string) {
  const label = version === 'latest' ? t('cfst.latestVersion') : version
  if (status.value?.installed) {
    const ok = await confirm({
      title: t('cfst.confirmInstall.title', { label }),
      description: t('cfst.confirmInstall.description', { version: status.value.version || '' }),
      confirmText: t('cfst.install'),
    })
    if (!ok) return
  }
  installing.value = version
  const id = toast.loading(t('cfst.installingLabel', { label }), { description: t('cfst.installingHint') })
  try {
    const r = await cfstApi.install(version)
    toast.success(t('cfst.installed', { version: r.version }), { id, description: undefined })
    await loadStatus()
    refreshIPFilesAfterBinaryChange(true)
  } catch {
    toast.dismiss(id)
  } finally {
    installing.value = ''
  }
}

// ---------- 导入本地文件 ----------
const MAX_UPLOAD = 64 << 20
const upload = reactive({
  open: false,
  file: null as File | null,
  version: '',
  progress: 0,
  uploading: false,
  dragging: false,
  error: '',
})
const fileInput = ref<HTMLInputElement>()

function openUpload() {
  Object.assign(upload, { open: true, file: null, version: '', progress: 0, error: '', dragging: false })
}

function setFile(f: File | undefined | null) {
  upload.error = ''
  if (!f) return
  if (f.size > MAX_UPLOAD) {
    upload.error = t('cfst.upload.tooLarge')
    return
  }
  upload.file = f
  // 文件名带版本号时预填，便于确认
  const m = /v\d+\.\d+(?:\.\d+)?/.exec(f.name)
  if (m && !upload.version) upload.version = m[0]
}

function onDrop(e: DragEvent) {
  upload.dragging = false
  setFile(e.dataTransfer?.files?.[0])
}

function onPick(e: Event) {
  const input = e.target as HTMLInputElement
  setFile(input.files?.[0])
  input.value = ''
}

const fmtSize = (n: number) => (n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MB` : `${Math.max(1, Math.round(n / 1024))} KB`)

async function submitUpload() {
  if (!upload.file) return
  upload.uploading = true
  upload.progress = 0
  try {
    const r = await cfstApi.upload(upload.file, upload.version.trim() || undefined, (p) => (upload.progress = p))
    toast.success(t('cfst.upload.done', { version: r.version }), { description: `${r.os}/${r.arch}` })
    upload.open = false
    await loadStatus()
    refreshIPFilesAfterBinaryChange(true)
  } catch {
    /* 已提示 */
  } finally {
    upload.uploading = false
  }
}

// ---------- 自动识别 ----------
const scan = reactive({ open: false, loading: false, loaded: false, list: [] as CfstCandidate[] })
const adopting = ref('')
const sourceLabel = (s: CfstCandidate['source']) => (s === 'path' ? 'PATH' : s === 'datadir' || s === 'bundled' ? t(`cfst.scan.source.${s}`) : s)

async function runScan() {
  scan.open = true
  scan.loading = true
  try {
    scan.list = (await cfstApi.scan()) ?? []
    scan.loaded = true
  } catch {
    /* 已提示 */
  } finally {
    scan.loading = false
  }
}

async function adopt(c: CfstCandidate) {
  adopting.value = c.path
  try {
    const r = await cfstApi.adopt(c.path, c.version || undefined)
    toast.success(t('cfst.scan.adopted', { version: r.version }), { description: c.path })
    scan.open = false
    await loadStatus()
    refreshIPFilesAfterBinaryChange(true)
  } catch {
    /* 已提示 */
  } finally {
    adopting.value = ''
  }
}

// ---------- 镜像测速 ----------
const mirrorOpen = ref(false)

// ---------- IP 文件 ----------
interface IPFileState {
  content: string
  original: string
  usingDefault: boolean
  defaultLines: number
  defaultContent: string
  loading: boolean
  saving: boolean
  loaded: boolean
  error: boolean
}

const ipTab = ref<IPFileKind>('v4')
const ipFiles = reactive<Record<IPFileKind, IPFileState>>({
  v4: { content: '', original: '', usingDefault: true, defaultLines: 0, defaultContent: '', loading: false, saving: false, loaded: false, error: false },
  v6: { content: '', original: '', usingDefault: true, defaultLines: 0, defaultContent: '', loading: false, saving: false, loaded: false, error: false },
})

const countLines = (s: string) => s.split(/\r?\n/).filter((l) => l.trim() && !l.trim().startsWith('#')).length

function applyIPFile(kind: IPFileKind, r: IPFile, preserveDraft = false) {
  const f = ipFiles[kind]
  const hasDraft = preserveDraft && f.loaded && f.content !== f.original
  if (!hasDraft) {
    f.content = r.content ?? ''
    f.original = f.content
  }
  f.usingDefault = r.usingDefault ?? countLines(r.content ?? '') === 0
  f.defaultLines = r.defaultLines ?? 0
  f.defaultContent = r.defaultContent ?? ''
  f.loaded = true
  f.error = false
}

function refreshIPFilesAfterBinaryChange(preserveDraft = false) {
  const other: IPFileKind = ipTab.value === 'v4' ? 'v6' : 'v4'
  if (ipFiles[other].loaded && ipFiles[other].content !== ipFiles[other].original) {
    loadIPFile(other, true)
  } else {
    ipFiles[other].loaded = false
  }
  loadIPFile(ipTab.value, preserveDraft)
}

async function loadIPFile(kind: IPFileKind, preserveDraft = false) {
  const f = ipFiles[kind]
  f.loading = true
  f.error = false
  try {
    applyIPFile(kind, await cfstApi.getIPFile(kind), preserveDraft)
  } catch {
    if (!f.loaded) f.error = true
  } finally {
    f.loading = false
  }
}

function onTab(v: unknown) {
  const k = (v === 'v6' ? 'v6' : 'v4') as IPFileKind
  ipTab.value = k
  if (!ipFiles[k].loaded) loadIPFile(k)
}

async function fillDefaultIPFile(kind: IPFileKind) {
  const f = ipFiles[kind]
  if (!f.defaultContent.trim()) {
    toast.info(t('cfst.ipFile.noDefault'))
    return
  }
  if (f.content.trim() && f.content.trim() !== f.defaultContent.trim()) {
    const ok = await confirm({
      title: t('cfst.ipFile.fillConfirmTitle'),
      description: t('cfst.ipFile.fillConfirmDesc'),
      confirmText: t('cfst.ipFile.fillDefault'),
    })
    if (!ok) return
  }
  f.content = f.defaultContent
}

async function saveIPFile(kind: IPFileKind) {
  const f = ipFiles[kind]
  f.saving = true
  try {
    const r = await cfstApi.saveIPFile(kind, f.content)
    applyIPFile(kind, r)
    toast.success(r.usingDefault ? t('cfst.ipFile.clearedToDefault') : t('cfst.ipFile.saved'))
  } catch {
    /* 已提示 */
  } finally {
    f.saving = false
  }
}

async function resetIPFile(kind: IPFileKind) {
  const f = ipFiles[kind]
  // 若服务器尚未保存自定义内容，仅清空本地未保存草稿
  if (f.usingDefault && !f.original) {
    f.content = ''
    return
  }
  const ok = await confirm({
    title: t('cfst.ipFile.resetTitle'),
    description: t('cfst.ipFile.resetDescription', { file: kind === 'v4' ? 'ip.txt' : 'ipv6.txt' }),
    confirmText: t('cfst.ipFile.reset'),
    destructive: true,
  })
  if (!ok) return
  f.saving = true
  try {
    applyIPFile(kind, await cfstApi.resetIPFile(kind))
    toast.success(t('cfst.ipFile.resetDone'))
  } catch {
    /* 已提示 */
  } finally {
    f.saving = false
  }
}

onMounted(() => {
  loadStatus()
  loadReleases()
  loadIPFile('v4')
})
</script>

<template>
  <div class="flex flex-col gap-4">
    <PageHeader :title="t('cfst.title')" :description="t('cfst.description')">
      <Button variant="outline" size="sm" @click="loadStatus(), loadReleases()"><RefreshCw />{{ t('common.refresh') }}</Button>
      <Button variant="outline" size="sm" :disabled="busy" @click="runScan"><ScanSearch />{{ t('cfst.scan.title') }}</Button>
      <Button variant="outline" size="sm" :disabled="busy" @click="openUpload"><Upload />{{ t('cfst.upload.title') }}</Button>
      <Button size="sm" :disabled="busy" @click="install('latest')">
        <Loader2 v-if="installing === 'latest'" class="animate-spin" /><CloudDownload v-else />{{ t('cfst.installLatest') }}
      </Button>
    </PageHeader>

    <Alert>
      <Info />
      <AlertDescription>
        <i18n-t keypath="cfst.intro" tag="p">
          <template #repo>
            <a href="https://github.com/XIU2/CloudflareSpeedTest" target="_blank" rel="noopener" class="text-primary hover:underline">XIU2/CloudflareSpeedTest</a>
          </template>
          <template #mirror>
            <InlineLink :icon="Gauge" @click="mirrorOpen = true">{{ t('cfst.mirror.title') }}</InlineLink>
          </template>
        </i18n-t>
      </AlertDescription>
    </Alert>

    <Alert v-if="upgrade && !busy" class="border-primary/40 bg-primary/5">
      <ArrowUpCircle class="text-primary!" />
      <AlertTitle>{{ t('cfst.upgrade.title', { tag: upgrade.tag }) }}</AlertTitle>
      <AlertDescription class="flex flex-wrap items-center justify-between gap-2">
        <span>{{ t('cfst.upgrade.description', { version: status?.version ?? '', time: fromNow(upgrade.publishedAt) }) }}</span>
        <Button size="sm" @click="install(upgrade.tag)"><Download />{{ t('cfst.upgrade.action') }}</Button>
      </AlertDescription>
    </Alert>

    <div class="grid grid-cols-1 gap-4 lg:grid-cols-3">
      <Card class="min-w-0 lg:col-span-1">
        <CardHeader>
          <CardTitle class="flex items-center gap-2"><PackageCheck class="text-muted-foreground size-4" />{{ t('cfst.current.title') }}</CardTitle>
          <CardAction>
            <ToneBadge v-if="status" :tone="status.installed ? 'success' : 'danger'">{{ status.installed ? t('cfst.current.installed') : t('cfst.current.notInstalled') }}</ToneBadge>
          </CardAction>
        </CardHeader>
        <CardContent class="grid grid-cols-1 gap-4">
          <div v-if="!status" class="grid grid-cols-1 gap-3"><Skeleton v-for="i in 4" :key="i" class="h-8" /></div>
          <template v-else>
            <div>
              <div class="stat-number">{{ status.version || '—' }}</div>
              <div class="text-muted-foreground mt-1 text-xs">{{ status.os }}/{{ status.arch }}</div>
            </div>
            <dl class="grid grid-cols-1 gap-3 text-sm">
              <div>
                <dt class="text-muted-foreground text-xs">{{ t('cfst.current.path') }}</dt>
                <dd class="mt-0.5 font-mono text-code break-all">{{ status.path || '-' }}</dd>
              </div>
              <div>
                <dt class="text-muted-foreground text-xs">{{ t('cfst.current.asset') }}</dt>
                <dd class="mt-0.5 font-mono text-code break-all">{{ status.asset || '-' }}</dd>
              </div>
            </dl>
            <div v-if="!status.installed && !busy" class="grid grid-cols-1 gap-2">
              <p class="text-muted-foreground text-xs">{{ t('cfst.current.emptyHint') }}</p>
              <div class="flex flex-wrap gap-2">
                <Button size="sm" @click="install('latest')"><CloudDownload />{{ t('cfst.installLatest') }}</Button>
                <Button variant="outline" size="sm" @click="openUpload"><Upload />{{ t('common.import') }}</Button>
                <Button variant="outline" size="sm" @click="runScan"><ScanSearch />{{ t('cfst.current.detect') }}</Button>
              </div>
            </div>
            <Alert v-if="installing || status.installing" class="border-info/40 bg-info/5">
              <Loader2 class="text-info! animate-spin" />
              <AlertTitle class="text-info">{{ installing && installing !== 'latest' ? t('cfst.installingLabel', { label: installing }) : t('cfst.installingNow') }}</AlertTitle>
              <AlertDescription>{{ t('cfst.installingHintFull') }}</AlertDescription>
            </Alert>
          </template>
        </CardContent>
      </Card>

      <Card class="min-w-0 gap-0 py-0 lg:col-span-2">
        <CardHeader class="border-b py-3 [.border-b]:pb-3">
          <CardTitle class="flex items-center gap-2"><CloudDownload class="text-muted-foreground size-4" />{{ t('cfst.releases.title') }}</CardTitle>
          <CardDescription>{{ t('cfst.releases.description') }}</CardDescription>
        </CardHeader>
        <CardContent class="p-0">
          <div v-if="releasesLoading && !releases.length" class="grid grid-cols-1 gap-3 p-5"><Skeleton v-for="i in 5" :key="i" class="h-8" /></div>
          <EmptyState v-else-if="releasesError" :icon="CircleAlert" compact :title="t('cfst.releases.loadFailed')" :description="t('cfst.releases.loadFailedHint')">
            <Button variant="outline" size="sm" @click="loadReleases"><RefreshCw />{{ t('common.retry') }}</Button>
          </EmptyState>
          <div v-else class="max-h-[420px] overflow-y-auto">
            <!-- 移动端堆叠列表：避免安装按钮与 GitHub 外链被裁切 -->
            <div class="divide-y sm:hidden">
              <div v-for="r in releases" :key="`m-${r.tag}`" class="grid grid-cols-1 gap-1.5 px-4 py-3">
                <div class="flex flex-wrap items-center gap-1.5">
                  <span class="font-mono text-sm font-medium">{{ r.tag }}</span>
                  <ToneBadge v-if="isCurrent(r.tag)" tone="success">{{ t('cfst.releases.current') }}</ToneBadge>
                  <ToneBadge v-if="latest?.tag === r.tag" tone="primary">{{ t('cfst.releases.latest') }}</ToneBadge>
                </div>
                <div v-if="r.name && r.name !== r.tag" class="text-muted-foreground line-clamp-2 text-xs break-words" :title="r.name">{{ r.name }}</div>
                <div class="flex flex-wrap items-center justify-between gap-2 pt-0.5">
                  <span class="text-muted-foreground text-xs tabular-nums" :title="fmtTime(r.publishedAt)">
                    {{ fmtTime(r.publishedAt, 'YYYY-MM-DD') }} · {{ fromNow(r.publishedAt) }}
                  </span>
                  <div class="flex shrink-0 items-center gap-1">
                    <Button v-if="r.assetAvailable" size="sm" variant="outline" class="whitespace-nowrap" :disabled="busy" @click="install(r.tag)">
                      <Loader2 v-if="installing === r.tag" class="animate-spin" /><RotateCcw v-else-if="isCurrent(r.tag)" /><Download v-else />
                      {{ isCurrent(r.tag) ? t('cfst.reinstall') : t('cfst.install') }}
                    </Button>
                    <Tooltip v-else>
                      <TooltipTrigger as-child>
                        <ToneBadge tone="neutral" class="cursor-default justify-center whitespace-nowrap" tabindex="0">{{ t('cfst.releases.unsupported') }}</ToneBadge>
                      </TooltipTrigger>
                      <TooltipContent>{{ t('cfst.releases.noAsset', { platform: status ? `${status.os}/${status.arch}` : t('cfst.releases.thisPlatform') }) }}</TooltipContent>
                    </Tooltip>
                    <Button variant="ghost" size="icon" class="text-muted-foreground size-8 shrink-0" as-child>
                      <a :href="releaseUrl(r.tag)" target="_blank" rel="noopener" :aria-label="t('cfst.releases.viewTagOnGitHub', { tag: r.tag })" :title="t('cfst.releases.viewOnGitHub')"><ExternalLink /></a>
                    </Button>
                  </div>
                </div>
              </div>
            </div>

            <!-- 桌面端表格：固定列宽防止长版本说明把操作列顶出容器 -->
            <div class="hidden sm:block">
              <Table class="table-fixed">
                <TableHeader>
                  <TableRow>
                    <TableHead class="pl-5">{{ t('cfst.releases.version') }}</TableHead>
                    <TableHead class="hidden w-28 xl:table-cell">{{ t('cfst.releases.publishedAt') }}</TableHead>
                    <TableHead class="w-44 pr-5 text-right whitespace-nowrap">{{ t('common.actions') }}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  <TableRow v-for="r in releases" :key="r.tag">
                    <TableCell class="min-w-0 pl-5 whitespace-normal">
                      <div class="flex flex-wrap items-center gap-1.5">
                        <span class="font-mono text-sm font-medium">{{ r.tag }}</span>
                        <ToneBadge v-if="isCurrent(r.tag)" tone="success">{{ t('cfst.releases.current') }}</ToneBadge>
                        <ToneBadge v-if="latest?.tag === r.tag" tone="primary">{{ t('cfst.releases.latest') }}</ToneBadge>
                      </div>
                      <div v-if="r.name && r.name !== r.tag" class="text-muted-foreground min-w-0 truncate text-xs" :title="r.name">{{ r.name }}</div>
                      <div class="text-muted-foreground mt-0.5 text-xs tabular-nums xl:hidden" :title="fmtTime(r.publishedAt)">
                        {{ fmtTime(r.publishedAt, 'YYYY-MM-DD') }} · {{ fromNow(r.publishedAt) }}
                      </div>
                    </TableCell>
                    <TableCell class="hidden text-xs whitespace-nowrap xl:table-cell" :title="fmtTime(r.publishedAt)">
                      <div class="tabular-nums">{{ fmtTime(r.publishedAt, 'YYYY-MM-DD') }}</div>
                      <div class="text-muted-foreground">{{ fromNow(r.publishedAt) }}</div>
                    </TableCell>
                    <TableCell class="pr-5 whitespace-nowrap">
                      <div class="flex items-center justify-end gap-1">
                        <Button v-if="r.assetAvailable" size="sm" variant="outline" class="min-w-22 whitespace-nowrap" :disabled="busy" @click="install(r.tag)">
                          <Loader2 v-if="installing === r.tag" class="animate-spin" /><RotateCcw v-else-if="isCurrent(r.tag)" /><Download v-else />
                          {{ isCurrent(r.tag) ? t('cfst.reinstall') : t('cfst.install') }}
                        </Button>
                        <Tooltip v-else>
                          <TooltipTrigger as-child>
                            <ToneBadge tone="neutral" class="min-w-22 cursor-default justify-center whitespace-nowrap" tabindex="0">{{ t('cfst.releases.unsupported') }}</ToneBadge>
                          </TooltipTrigger>
                          <TooltipContent>{{ t('cfst.releases.noAsset', { platform: status ? `${status.os}/${status.arch}` : t('cfst.releases.thisPlatform') }) }}</TooltipContent>
                        </Tooltip>
                        <Tooltip>
                          <TooltipTrigger as-child>
                            <Button variant="ghost" size="icon" class="text-muted-foreground size-8 shrink-0" as-child>
                              <a :href="releaseUrl(r.tag)" target="_blank" rel="noopener" :aria-label="t('cfst.releases.viewTagOnGitHub', { tag: r.tag })"><ExternalLink /></a>
                            </Button>
                          </TooltipTrigger>
                          <TooltipContent>{{ t('cfst.releases.viewOnGitHub') }}</TooltipContent>
                        </Tooltip>
                      </div>
                    </TableCell>
                  </TableRow>
                </TableBody>
              </Table>
            </div>
          </div>
        </CardContent>
      </Card>
    </div>

    <Card>
      <CardHeader>
        <CardTitle class="flex items-center gap-2"><FileText class="text-muted-foreground size-4" />{{ t('cfst.ipFile.title') }}</CardTitle>
        <CardDescription>{{ t('cfst.ipFile.description') }}</CardDescription>
      </CardHeader>
      <CardContent>
        <Tabs :model-value="ipTab" @update:model-value="onTab">
          <TabsList>
            <TabsTrigger value="v4">IPv4 · ip.txt</TabsTrigger>
            <TabsTrigger value="v6">IPv6 · ipv6.txt</TabsTrigger>
          </TabsList>
          <TabsContent v-for="k in ['v4', 'v6'] as const" :key="k" :value="k" class="mt-3">
            <Skeleton v-if="ipFiles[k].loading && !ipFiles[k].loaded" class="h-72" />
            <EmptyState
              v-else-if="ipFiles[k].error && !ipFiles[k].loaded"
              :icon="CircleAlert"
              compact
              :title="t('cfst.ipFile.loadFailed')"
              :description="t('cfst.ipFile.loadFailedHint')"
            >
              <Button variant="outline" size="sm" @click="loadIPFile(k)"><RefreshCw />{{ t('common.retry') }}</Button>
            </EmptyState>
            <template v-else>
              <div class="mb-2.5 flex flex-wrap items-center gap-2">
                <ToneBadge v-if="countLines(ipFiles[k].content) === 0 && ipFiles[k].content === ipFiles[k].original" tone="info">
                  {{ ipFiles[k].defaultLines > 0 ? t('cfst.ipFile.usingDefaultCount', { n: ipFiles[k].defaultLines }) : t('cfst.ipFile.usingDefault') }}
                </ToneBadge>
                <ToneBadge v-else-if="countLines(ipFiles[k].content) === 0" tone="neutral">
                  {{ ipFiles[k].defaultLines > 0 ? t('cfst.ipFile.willUseDefaultCount', { n: ipFiles[k].defaultLines }) : t('cfst.ipFile.willUseDefault') }}
                </ToneBadge>
                <ToneBadge v-else tone="primary">
                  {{ t('cfst.ipFile.customCount', { n: countLines(ipFiles[k].content) }) }}
                </ToneBadge>
                <ToneBadge v-if="ipFiles[k].content !== ipFiles[k].original" tone="warning">{{ t('cfst.ipFile.unsaved') }}</ToneBadge>
              </div>
              <Textarea
                v-model="ipFiles[k].content"
                spellcheck="false"
                class="scrollbar-thin h-72 resize-y font-mono text-log"
                :placeholder="t('cfst.ipFile.placeholder')"
              />
              <div class="mt-3 flex flex-wrap items-center gap-2">
                <span class="text-muted-foreground text-xs">
                  {{ countLines(ipFiles[k].content) === 0 ? t('cfst.ipFile.defaultHint') : t('cfst.ipFile.customHint') }}
                </span>
                <div class="ml-auto flex flex-wrap gap-2">
                  <Button
                    variant="outline"
                    size="sm"
                    :disabled="ipFiles[k].saving || !ipFiles[k].defaultContent"
                    @click="fillDefaultIPFile(k)"
                  >
                    <FileDown />{{ t('cfst.ipFile.fillDefault') }}
                  </Button>
                  <Button
                    variant="outline"
                    size="sm"
                    :disabled="ipFiles[k].saving || (ipFiles[k].usingDefault && !ipFiles[k].content)"
                    @click="resetIPFile(k)"
                  >
                    <RotateCcw />{{ t('cfst.ipFile.reset') }}
                  </Button>
                  <Button size="sm" :disabled="ipFiles[k].saving || ipFiles[k].content === ipFiles[k].original" @click="saveIPFile(k)">
                    <Loader2 v-if="ipFiles[k].saving" class="animate-spin" /><Save v-else />{{ t('common.save') }}
                  </Button>
                </div>
              </div>
            </template>
          </TabsContent>
        </Tabs>
      </CardContent>
    </Card>

    <!-- 导入本地文件 -->
    <Dialog v-model:open="upload.open">
      <DialogContent class="sm:max-w-lg" @interact-outside="upload.uploading && $event.preventDefault()">
        <DialogHeader>
          <DialogTitle>{{ t('cfst.upload.title') }}</DialogTitle>
          <DialogDescription>{{ t('cfst.upload.description') }}</DialogDescription>
        </DialogHeader>
        <div class="grid grid-cols-1 gap-4">
          <div
            role="button"
            tabindex="0"
            :class="[
              'flex cursor-pointer flex-col items-center justify-center gap-2 rounded-lg border border-dashed px-4 py-8 text-center transition-colors',
              upload.dragging ? 'border-primary bg-primary/5' : 'hover:border-primary/50 hover:bg-muted/40',
              upload.uploading ? 'pointer-events-none opacity-60' : '',
            ]"
            @click="fileInput?.click()"
            @keydown.enter.prevent="fileInput?.click()"
            @keydown.space.prevent="fileInput?.click()"
            @dragenter.prevent="upload.dragging = true"
            @dragover.prevent="upload.dragging = true"
            @dragleave.prevent="upload.dragging = false"
            @drop.prevent="onDrop"
          >
            <Upload class="text-muted-foreground size-6" />
            <i18n-t keypath="cfst.upload.drop" tag="div" class="text-sm">
              <template #pick><span class="text-primary">{{ t('cfst.upload.pick') }}</span></template>
            </i18n-t>
            <div class="text-muted-foreground text-xs">{{ t('cfst.upload.platformCheck', { platform: status ? `${status.os}/${status.arch}` : '—' }) }}</div>
            <input ref="fileInput" type="file" class="hidden" @change="onPick" />
          </div>
          <p v-if="upload.error" class="text-destructive text-xs">{{ upload.error }}</p>

          <div v-if="upload.file" class="flex items-center gap-3 rounded-lg border px-3 py-2">
            <FileArchive class="text-muted-foreground size-5 shrink-0" />
            <div class="min-w-0 flex-1">
              <div class="truncate text-sm font-medium" :title="upload.file.name">{{ upload.file.name }}</div>
              <div class="text-muted-foreground text-xs">{{ fmtSize(upload.file.size) }}</div>
            </div>
            <Button v-if="!upload.uploading" variant="ghost" size="icon" class="size-7" :aria-label="t('cfst.upload.remove')" @click="upload.file = null"><X /></Button>
          </div>

          <FormItem :label="t('cfst.upload.version')" for="cfst-version" :help="t('cfst.upload.versionHelp')">
            <Input id="cfst-version" v-model="upload.version" :placeholder="t('cfst.upload.versionPlaceholder')" class="font-mono" :disabled="upload.uploading" />
          </FormItem>

          <div v-if="upload.uploading" class="grid grid-cols-1 gap-1.5">
            <Progress :model-value="upload.progress" />
            <div class="text-muted-foreground text-xs">{{ upload.progress < 100 ? t('cfst.upload.progress', { n: upload.progress }) : t('cfst.upload.verifying') }}</div>
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" :disabled="upload.uploading" @click="upload.open = false">{{ t('common.cancel') }}</Button>
          <Button :disabled="!upload.file || upload.uploading" @click="submitUpload">
            <Loader2 v-if="upload.uploading" class="animate-spin" /><Upload v-else />{{ t('common.import') }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <!-- 自动识别 -->
    <Dialog v-model:open="scan.open">
      <DialogContent class="flex max-h-[85dvh] flex-col sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{{ t('cfst.scan.title') }}</DialogTitle>
          <DialogDescription>{{ t('cfst.scan.description') }}</DialogDescription>
        </DialogHeader>
        <div class="-mx-4 min-h-0 flex-1 overflow-y-auto px-4 sm:-mx-6 sm:px-6">
          <div v-if="scan.loading" class="grid grid-cols-1 gap-2"><Skeleton v-for="i in 3" :key="i" class="h-16" /></div>
          <EmptyState
            v-else-if="!scan.list.length"
            :icon="ScanSearch"
            compact
            :title="scan.loaded ? t('cfst.scan.notFound') : t('cfst.scan.failed')"
            :description="t('cfst.scan.emptyHint')"
          >
            <Button variant="outline" size="sm" @click="(scan.open = false), openUpload()"><Upload />{{ t('cfst.upload.title') }}</Button>
          </EmptyState>
          <div v-else class="divide-y rounded-lg border">
            <div v-for="c in scan.list" :key="c.path" class="flex flex-wrap items-center gap-3 px-3 py-2.5 sm:flex-nowrap">
              <div class="min-w-0 flex-1">
                <div class="font-mono text-code break-all">{{ c.path }}</div>
                <div class="mt-1 flex flex-wrap items-center gap-1.5">
                  <ToneBadge>{{ sourceLabel(c.source) }}</ToneBadge>
                  <ToneBadge>{{ c.version || t('cfst.scan.versionUnknown') }}</ToneBadge>
                  <ToneBadge v-if="c.os || c.arch">{{ c.os || '?' }}/{{ c.arch || '?' }}</ToneBadge>
                  <ToneBadge :tone="c.compatible ? 'success' : 'danger'">{{ c.compatible ? t('cfst.scan.compatible') : t('cfst.scan.incompatible') }}</ToneBadge>
                </div>
                <div v-if="!c.compatible && c.message" class="text-destructive mt-1 text-xs">{{ c.message }}</div>
              </div>
              <Button size="sm" variant="outline" class="shrink-0" :disabled="!c.compatible || !!adopting" @click="adopt(c)">
                <Loader2 v-if="adopting === c.path" class="animate-spin" />{{ t('cfst.scan.use') }}
              </Button>
            </div>
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" :disabled="scan.loading" @click="runScan"><RefreshCw />{{ t('cfst.scan.rescan') }}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <!-- 镜像测速 -->
    <Dialog v-model:open="mirrorOpen">
      <DialogContent class="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{{ t('cfst.mirror.title') }}</DialogTitle>
          <DialogDescription>{{ t('cfst.mirror.description') }}</DialogDescription>
        </DialogHeader>
        <MirrorPicker />
      </DialogContent>
    </Dialog>
  </div>
</template>
