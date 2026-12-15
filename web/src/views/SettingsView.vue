<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { toast } from 'vue-sonner'
import {
  ArrowRight,
  Bell,
  CircleArrowUp,
  CircleCheck,
  CircleX,
  ClipboardCopy,
  Clock,
  Code2,
  Copy,
  Cpu,
  DatabaseBackup,
  Download,
  ExternalLink,
  Eye,
  EyeOff,
  FileInput,
  FolderOpen,
  Gauge,
  GitCommitHorizontal,
  Globe,
  Hammer,
  Info,
  KeyRound,
  Loader2,
  Monitor,
  Package,
  RefreshCw,
  RotateCcw,
  Save,
  Server,
  ShieldAlert,
  ShieldCheck,
  SlidersHorizontal,
  Tag,
  Terminal,
  Timer,
  Upload,
  Webhook,
} from '@lucide/vue'
import { backupApi, settingsApi, systemApi, tasksApi } from '@/api'
import type { Settings, SystemInfo, Task } from '@/api/types'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import ChangePasswordDialog from '@/components/ChangePasswordDialog.vue'
import CodeBlock from '@/components/CodeBlock.vue'
import CopyText from '@/components/CopyText.vue'
import FormItem from '@/components/FormItem.vue'
import InlineLink from '@/components/InlineLink.vue'
import MirrorPicker from '@/components/MirrorPicker.vue'
import NumInput from '@/components/NumInput.vue'
import PageHeader from '@/components/PageHeader.vue'
import SettingRow from '@/components/SettingRow.vue'
import ToneBadge from '@/components/ToneBadge.vue'
import { confirm } from '@/composables/useConfirm'
import { useAuthStore } from '@/stores/auth'
import { useUpdateStore } from '@/stores/update'
import { copyText, dayjs, fmtTime, fromNow, saveBlob } from '@/utils/format'

type SettingsTab = 'general' | 'webhook' | 'backup' | 'system'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const update = useUpdateStore()

const activeTab = ref<SettingsTab>('general')

const NAV_TABS = computed<{ id: SettingsTab; title: string; icon: typeof SlidersHorizontal; dot?: 'success' | 'primary' }[]>(() => [
  { id: 'general', title: t('settings.tabs.general'), icon: SlidersHorizontal },
  {
    id: 'webhook',
    title: t('settings.tabs.webhook'),
    icon: Webhook,
    dot: settings.value?.hookEnabled ? 'success' : undefined,
  },
  { id: 'backup', title: t('settings.tabs.backup'), icon: DatabaseBackup },
  {
    id: 'system',
    title: t('settings.tabs.system'),
    icon: Server,
    dot: update.info?.available ? 'primary' : undefined,
  },
])

const mounted = ref(false)
const pendingSecurityScroll = ref(false)

function resolveTabFromHash(hash: string): { tab: SettingsTab; scrollSecurity: boolean } {
  const clean = hash.replace(/^#/, '')
  if (clean === 'security') return { tab: 'general', scrollSecurity: true }
  if (clean === 'webhook' || clean === 'backup' || clean === 'system' || clean === 'general') {
    return { tab: clean, scrollSecurity: false }
  }
  return { tab: 'general', scrollSecurity: false }
}

function flushSecurityScroll() {
  if (!pendingSecurityScroll.value || !mounted.value || !settings.value || activeTab.value !== 'general') return
  pendingSecurityScroll.value = false
  nextTick(() => {
    const el = document.getElementById('security')
    if (el) el.scrollIntoView({ behavior: 'smooth', block: 'start' })
  })
}

function syncTabFromHash(hash: string) {
  const { tab, scrollSecurity } = resolveTabFromHash(hash)
  activeTab.value = tab
  pendingSecurityScroll.value = scrollSecurity
  flushSecurityScroll()
}

function selectTab(tab: SettingsTab) {
  activeTab.value = tab
  pendingSecurityScroll.value = false
  if (route.hash !== `#${tab}`) router.replace({ hash: `#${tab}` })
}

watch(() => route.hash, syncTabFromHash, { immediate: true })

// ---------- 常规设置 ----------
const settings = ref<Settings | null>(null)
const form = reactive({ githubMirror: '', historyRetentionDays: 30 as number | undefined, notifyTitlePrefix: '' })
const saving = ref(false)
const mirrorOpen = ref(false)
const pwdOpen = ref(false)
const info = ref<SystemInfo | null>(null)

function applySettings(s: Settings, resetForm = true) {
  settings.value = s
  if (resetForm) {
    form.githubMirror = s.githubMirror ?? ''
    form.historyRetentionDays = s.historyRetentionDays ?? 30
    form.notifyTitlePrefix = s.notifyTitlePrefix ?? ''
  }
  flushSecurityScroll()
}

const retentionInvalid = computed(() => form.historyRetentionDays === undefined || !Number.isFinite(form.historyRetentionDays))

const generalDirty = computed(() => {
  const s = settings.value
  if (!s) return false
  return (
    form.githubMirror.trim() !== (s.githubMirror ?? '').trim() ||
    form.historyRetentionDays !== (s.historyRetentionDays ?? 30) ||
    form.notifyTitlePrefix !== (s.notifyTitlePrefix ?? '')
  )
})

function resetGeneral() {
  if (settings.value) applySettings(settings.value)
}

function onMirrorSelected(mirror: string) {
  form.githubMirror = mirror
  if (settings.value) settings.value = { ...settings.value, githubMirror: mirror }
  mirrorOpen.value = false
}

const RETENTION_PRESETS = computed(() => [
  { value: 7, label: t('settings.general.presetDays', { n: 7 }) },
  { value: 30, label: t('settings.general.presetDays', { n: 30 }) },
  { value: 90, label: t('settings.general.presetDays', { n: 90 }) },
  { value: 0, label: t('settings.general.presetForever') },
])

const notifyTitlePreview = computed(() => {
  const prefix = form.notifyTitlePrefix.trim()
  const sample = t('settings.general.titlePreviewSample')
  return prefix ? `${prefix} ${sample}` : sample
})

async function load() {
  try {
    applySettings(await settingsApi.get())
  } catch {
    /* 已提示 */
  }
}

async function saveGeneral() {
  if (retentionInvalid.value) return
  saving.value = true
  try {
    applySettings(
      await settingsApi.update({
        githubMirror: form.githubMirror.trim(),
        historyRetentionDays: form.historyRetentionDays!,
        notifyTitlePrefix: form.notifyTitlePrefix,
      }),
    )
    toast.success(t('settings.saved'))
  } catch {
    /* 已提示 */
  } finally {
    saving.value = false
  }
}

// ---------- Webhook ----------
const hookSaving = ref(false)
const regenerating = ref(false)
const revealToken = ref(false)
const hookTasks = ref<Task[]>([])
const selectedTaskId = ref<string>('__generic__')
const hookAuthMode = ref<'query' | 'bearer'>('query')

async function loadHookTasks() {
  try {
    const list = (await tasksApi.list()) ?? []
    hookTasks.value = list
    if (selectedTaskId.value !== '__generic__' && !list.some((task) => String(task.id) === selectedTaskId.value)) {
      selectedTaskId.value = '__generic__'
    }
  } catch {
    /* 已提示或忽略 */
  }
}

async function toggleHook(v: boolean) {
  hookSaving.value = true
  try {
    applySettings(await settingsApi.update({ hookEnabled: v }), false)
    toast.success(v ? t('settings.webhook.enabledToast') : t('settings.webhook.disabledToast'))
  } catch {
    /* 已提示 */
  } finally {
    hookSaving.value = false
  }
}

async function regenerate() {
  const ok = await confirm({
    title: t('settings.webhook.regenerateTitle'),
    description: t('settings.webhook.regenerateDescription'),
    confirmText: t('settings.webhook.regenerate'),
    destructive: true,
  })
  if (!ok) return
  regenerating.value = true
  try {
    applySettings(await settingsApi.regenerateHookToken(), false)
    toast.success(t('settings.webhook.regenerated'))
  } catch {
    /* 已提示 */
  } finally {
    regenerating.value = false
  }
}

function maskToken(tk: string) {
  if (!tk) return ''
  if (tk.length <= 8) return '••••••••'
  return `${tk.slice(0, 4)}••••••••${tk.slice(-4)}`
}

const maskedToken = computed(() => maskToken(settings.value?.hookToken ?? ''))

function buildCurl(token: string) {
  const idPart = selectedTaskId.value === '__generic__' ? '{taskId}' : selectedTaskId.value
  const base = `${window.location.origin}/api/hooks/tasks/${idPart}/run`
  if (hookAuthMode.value === 'bearer') {
    return `curl -X POST -H "Authorization: Bearer ${token}" "${base}"`
  }
  return `curl -X POST "${base}?token=${token}"`
}

const actualCurl = computed(() => buildCurl(settings.value?.hookToken ?? ''))
const displayCurl = computed(() => {
  const tk = settings.value?.hookToken ?? ''
  return buildCurl(revealToken.value ? tk : maskToken(tk))
})

function setHookAuthMode(v: unknown) {
  hookAuthMode.value = v === 'bearer' ? 'bearer' : 'query'
}

// ---------- 备份与迁移 ----------
const downloading = ref(false)
const restoring = ref(false)
const fileInput = ref<HTMLInputElement>()

async function downloadBackup() {
  const ok = await confirm({
    title: t('settings.backup.download'),
    description: t('settings.backup.downloadDescription'),
    confirmText: t('settings.backup.downloadConfirm'),
  })
  if (!ok) return
  downloading.value = true
  try {
    const { blob, filename } = await backupApi.download()
    saveBlob(blob, filename || `cfst-ddns-backup-${dayjs().format('YYYYMMDD-HHmmss')}.json`)
  } catch {
    /* 已提示 */
  } finally {
    downloading.value = false
  }
}

async function onFile(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  let data: unknown
  try {
    data = JSON.parse(await file.text())
  } catch {
    toast.error(t('settings.backup.invalidJson'))
    return
  }
  const ok1 = await confirm({
    title: t('settings.backup.restoreTitle'),
    description: t('settings.backup.restoreDescription', { file: file.name }),
    confirmText: t('settings.backup.continue'),
    destructive: true,
  })
  if (!ok1) return
  const ok2 = await confirm({
    title: t('settings.backup.confirmAgainTitle'),
    description: t('settings.backup.confirmAgainDescription'),
    confirmText: t('settings.backup.confirmRestore'),
    destructive: true,
  })
  if (!ok2) return
  restoring.value = true
  try {
    await backupApi.restore(data)
    toast.success(t('settings.backup.restored'))
    await Promise.all([load(), loadHookTasks(), update.load().catch(() => {})])
  } catch {
    /* 已提示 */
  } finally {
    restoring.value = false
  }
}

// ---------- 版本与系统信息 ----------
const updateSaving = ref(false)

const commitUrl = computed(() => {
  const i = info.value
  return i && /^[0-9a-f]{7,40}$/.test(i.commit) ? `${i.repoUrl}/commit/${i.commit}` : ''
})
const runUrl = computed(() => (info.value?.runId ? `${info.value.repoUrl}/actions/runs/${info.value.runId}` : ''))

async function toggleUpdateCheck(v: boolean) {
  updateSaving.value = true
  try {
    applySettings(await settingsApi.update({ updateCheck: v }), false)
    if (v) update.load().catch(() => {})
  } catch {
    /* 已提示 */
  } finally {
    updateSaving.value = false
  }
}

function checkNow() {
  update.load(true).catch(() => {})
}

function copyDiagnostic() {
  const i = info.value
  if (!i) return
  const lines = [
    `cfst-ddns ${i.version}`,
    `Commit: ${i.commit || '-'}`,
    `Build: ${i.buildId ? `#${i.buildId}` : '-'}`,
    `BuildTime: ${fmtTime(i.buildTime)}`,
    `Go: ${i.goVersion}`,
    `Platform: ${i.os}/${i.arch}`,
    `Timezone: ${i.timezone}`,
    `StartedAt: ${fmtTime(i.startedAt)}`,
  ]
  copyText(lines.join('\n'), t('settings.system.diagnosticCopied'))
}

onMounted(() => {
  mounted.value = true
  load()
  systemApi
    .info()
    .then((r) => (info.value = r))
    .catch(() => {})
  loadHookTasks()
  update.load().catch(() => {})
})
</script>

<template>
  <div class="mx-auto flex w-full max-w-5xl flex-col gap-4">
    <PageHeader :title="t('settings.title')" :description="t('settings.description')" />

    <div class="grid grid-cols-1 gap-5 lg:grid-cols-[200px_minmax(0,1fr)]">
      <!-- 桌面端左侧分类标签 -->
      <nav class="hidden lg:block" :aria-label="t('settings.title')">
        <ul class="sticky top-20 grid grid-cols-1 gap-1 text-sm">
          <li v-for="tab in NAV_TABS" :key="tab.id">
            <button
              type="button"
              :aria-current="activeTab === tab.id ? 'page' : undefined"
              :class="[
                'flex w-full items-center gap-2.5 rounded-lg px-3 py-2 text-left transition-colors',
                activeTab === tab.id
                  ? 'bg-accent text-foreground font-medium shadow-2xs'
                  : 'text-muted-foreground hover:bg-accent/50 hover:text-foreground',
              ]"
              @click="selectTab(tab.id)"
            >
              <component :is="tab.icon" :class="['size-4 shrink-0', activeTab === tab.id ? 'text-primary' : '']" />
              <span class="min-w-0 flex-1 truncate">{{ tab.title }}</span>
              <span
                v-if="tab.dot"
                :class="['size-2 shrink-0 rounded-full', tab.dot === 'success' ? 'bg-success' : 'bg-primary']"
              />
            </button>
          </li>
        </ul>
      </nav>

      <!-- 主内容区 -->
      <div class="flex min-w-0 flex-col gap-4">
        <!-- 移动端顶部横向分类栏 -->
        <div class="scrollbar-thin -mx-3 flex gap-1.5 overflow-x-auto px-3 pb-1 sm:-mx-4 sm:px-4 md:-mx-6 md:px-6 lg:hidden">
          <Button
            v-for="tab in NAV_TABS"
            :key="tab.id"
            :variant="activeTab === tab.id ? 'secondary' : 'outline'"
            size="sm"
            class="shrink-0"
            :aria-current="activeTab === tab.id ? 'page' : undefined"
            @click="selectTab(tab.id)"
          >
            <component :is="tab.icon" :class="['size-3.5', activeTab === tab.id ? 'text-primary' : '']" />
            {{ tab.title }}
            <span
              v-if="tab.dot"
              :class="['size-1.5 rounded-full', tab.dot === 'success' ? 'bg-success' : 'bg-primary']"
            />
          </Button>
        </div>

        <!-- Tab 1: 常规与安全 -->
        <template v-if="activeTab === 'general'">
          <Card>
            <CardHeader class="border-b">
              <CardTitle class="flex items-center gap-2">
                <SlidersHorizontal class="text-primary size-4 shrink-0" />{{ t('settings.general.title') }}
              </CardTitle>
              <CardDescription>{{ t('settings.general.description') }}</CardDescription>
            </CardHeader>
            <CardContent class="grid grid-cols-1 gap-4">
              <Skeleton v-if="!settings" class="h-48" />
              <template v-else>
                <!-- GitHub 镜像 -->
                <FormItem for="mirror">
                  <template #label>
                    <span class="inline-flex flex-wrap items-center gap-2">
                      <span>{{ t('settings.general.mirror') }}</span>
                      <ToneBadge :tone="form.githubMirror.trim() ? 'info' : 'neutral'">
                        {{ form.githubMirror.trim() ? t('settings.general.mirrorModeProxy') : t('settings.general.mirrorModeDirect') }}
                      </ToneBadge>
                    </span>
                  </template>
                  <div class="flex flex-wrap gap-2">
                    <Input
                      id="mirror"
                      v-model="form.githubMirror"
                      class="min-w-44 flex-1 font-mono"
                      :placeholder="t('settings.general.mirrorPlaceholder', { url: '{url}' })"
                    />
                    <Button type="button" variant="outline" class="shrink-0" @click="mirrorOpen = true">
                      <Gauge />{{ t('settings.general.mirrorPick') }}
                    </Button>
                  </div>
                  <template #help>
                    <i18n-t keypath="settings.general.mirrorHelp">
                      <template #format><code>https://ghfast.top/{url}</code></template>
                      <template #token>{url}</template>
                      <template #mirror><code>https://mirror.example</code></template>
                      <template #github><code>https://github.com</code></template>
                    </i18n-t>
                  </template>
                </FormItem>

                <!-- 执行历史保留天数 -->
                <FormItem
                  :label="t('settings.general.retention')"
                  :error="retentionInvalid ? t('settings.general.retentionRequired') : undefined"
                >
                  <div class="flex flex-wrap items-center gap-2">
                    <NumInput
                      v-model="form.historyRetentionDays"
                      :min="0"
                      :max="3650"
                      :suffix="t('settings.general.daysUnit')"
                      class="w-36 shrink-0"
                    />
                    <div class="flex flex-wrap items-center gap-1.5">
                      <button
                        v-for="p in RETENTION_PRESETS"
                        :key="p.value"
                        type="button"
                        :class="[
                          'h-8 rounded-md border px-2.5 text-xs transition-colors',
                          form.historyRetentionDays === p.value
                            ? 'border-primary/50 bg-primary/10 text-primary font-medium'
                            : 'text-muted-foreground hover:bg-accent hover:text-foreground',
                        ]"
                        @click="form.historyRetentionDays = p.value"
                      >
                        {{ p.label }}
                      </button>
                    </div>
                  </div>
                  <template #help>
                    <span>{{ t('settings.general.retentionHelp') }}</span>
                    {{ ' ' }}
                    <InlineLink to="/runs">{{ t('settings.general.manageRuns') }}</InlineLink>
                  </template>
                </FormItem>

                <!-- 通知标题前缀 + 实时预览 -->
                <FormItem :label="t('settings.general.titlePrefix')" for="prefix" :help="t('settings.general.titlePrefixHelp')">
                  <Input
                    id="prefix"
                    v-model="form.notifyTitlePrefix"
                    maxlength="32"
                    class="max-w-md"
                    :placeholder="t('settings.general.titlePrefixPlaceholder')"
                  />
                  <div class="bg-muted/40 mt-2 flex items-center gap-2 rounded-lg border px-3 py-2 text-xs">
                    <Bell class="text-muted-foreground size-3.5 shrink-0" />
                    <span class="text-muted-foreground shrink-0">{{ t('settings.general.titlePreview') }}</span>
                    <span class="min-w-0 truncate font-medium" :title="notifyTitlePreview">{{ notifyTitlePreview }}</span>
                  </div>
                </FormItem>
              </template>
            </CardContent>
            <CardFooter class="flex flex-wrap items-center justify-between gap-2 border-t">
              <span v-if="generalDirty" class="text-warning text-xs">{{ t('settings.general.unsavedHint') }}</span>
              <span v-else class="text-muted-foreground text-xs">{{ t('settings.general.syncedHint') }}</span>
              <div class="flex items-center gap-2">
                <Button v-if="generalDirty" type="button" variant="outline" size="sm" :disabled="saving" @click="resetGeneral">
                  <RotateCcw />{{ t('settings.general.discard') }}
                </Button>
                <Button size="sm" :disabled="saving || !settings || !generalDirty || retentionInvalid" @click="saveGeneral">
                  <Loader2 v-if="saving" class="animate-spin" /><Save v-else />{{ t('common.save') }}
                </Button>
              </div>
            </CardFooter>
          </Card>

          <!-- 账号与安全 -->
          <Card id="security" class="scroll-mt-20">
            <CardHeader class="border-b">
              <CardTitle class="flex items-center gap-2">
                <ShieldCheck class="text-primary size-4 shrink-0" />{{ t('settings.security.title') }}
              </CardTitle>
              <CardDescription>{{ t('settings.security.description') }}</CardDescription>
            </CardHeader>
            <CardContent class="grid grid-cols-1 gap-3">
              <div class="bg-muted/30 flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3.5">
                <div class="flex min-w-0 items-center gap-3">
                  <div class="bg-primary/10 text-primary flex size-10 shrink-0 items-center justify-center rounded-full text-sm font-semibold uppercase">
                    {{ (auth.username || 'A').slice(0, 1) }}
                  </div>
                  <div class="min-w-0">
                    <div class="flex flex-wrap items-center gap-2">
                      <span class="truncate text-sm font-medium">{{ auth.username || 'admin' }}</span>
                      <ToneBadge tone="info">{{ t('settings.security.roleAdmin') }}</ToneBadge>
                    </div>
                    <p class="text-muted-foreground mt-0.5 text-xs">{{ t('settings.security.sessionHint') }}</p>
                  </div>
                </div>
                <Button variant="outline" size="sm" class="shrink-0" @click="pwdOpen = true">
                  <KeyRound />{{ t('components.changePassword.title') }}
                </Button>
              </div>
              <div class="flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3.5 py-2.5 text-xs">
                <div class="text-muted-foreground flex min-w-0 items-center gap-2">
                  <Terminal class="size-3.5 shrink-0" />
                  <span>{{ t('settings.security.resetHint') }}</span>
                </div>
                <InlineLink to="/help?faq=forgotPassword#faq" :icon="ExternalLink" class="shrink-0">{{ t('settings.security.viewResetCmd') }}</InlineLink>
              </div>
            </CardContent>
          </Card>
        </template>

        <!-- Tab 2: Webhook 触发 -->
        <Card v-else-if="activeTab === 'webhook'">
          <CardHeader :class="settings?.hookEnabled ? 'border-b' : ''">
            <CardTitle class="flex items-center gap-2">
              <Webhook class="text-primary size-4 shrink-0" />{{ t('settings.webhook.title') }}
            </CardTitle>
            <CardDescription>{{ t('settings.webhook.description') }}</CardDescription>
            <CardAction class="self-center">
              <Switch
                :model-value="settings?.hookEnabled ?? false"
                :disabled="!settings || hookSaving"
                :aria-label="t('settings.webhook.enable')"
                @update:model-value="toggleHook"
              />
            </CardAction>
          </CardHeader>
          <CardContent v-if="settings?.hookEnabled" class="grid grid-cols-1 gap-4">
            <FormItem :label="t('settings.webhook.token')" :help="t('settings.webhook.tokenHelp')">
              <div class="flex flex-wrap gap-2">
                <div class="relative min-w-44 flex-1">
                  <Input
                    type="text"
                    :model-value="revealToken ? settings.hookToken : maskedToken"
                    readonly
                    autocomplete="off"
                    class="pr-9 font-mono"
                  />
                  <button
                    type="button"
                    class="text-muted-foreground hover:text-foreground absolute inset-y-0 right-0 flex w-9 items-center justify-center"
                    :aria-label="revealToken ? t('settings.webhook.hideToken') : t('settings.webhook.showToken')"
                    @click="revealToken = !revealToken"
                  >
                    <EyeOff v-if="revealToken" class="size-4" />
                    <Eye v-else class="size-4" />
                  </button>
                </div>
                <Button
                  variant="outline"
                  size="icon"
                  class="shrink-0"
                  :title="t('common.copy')"
                  :aria-label="t('common.copy')"
                  @click="copyText(settings.hookToken)"
                >
                  <Copy />
                </Button>
                <Button variant="outline" class="shrink-0" :disabled="regenerating" @click="regenerate">
                  <Loader2 v-if="regenerating" class="animate-spin" /><RefreshCw v-else />{{ t('settings.webhook.regenerate') }}
                </Button>
              </div>
            </FormItem>

            <FormItem :label="t('settings.webhook.example')">
              <div class="grid grid-cols-1 gap-2.5">
                <div class="flex flex-wrap items-center gap-2">
                  <Select v-model="selectedTaskId">
                    <SelectTrigger class="w-full sm:w-64">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="__generic__">{{ t('settings.webhook.genericTask', { taskId: '{taskId}' }) }}</SelectItem>
                      <SelectItem v-for="task in hookTasks" :key="task.id" :value="String(task.id)">
                        #{{ task.id }} · {{ task.name }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <Tabs :model-value="hookAuthMode" @update:model-value="setHookAuthMode">
                    <TabsList class="h-9">
                      <TabsTrigger value="query" class="text-xs">{{ t('settings.webhook.authQuery') }}</TabsTrigger>
                      <TabsTrigger value="bearer" class="text-xs">{{ t('settings.webhook.authBearer') }}</TabsTrigger>
                    </TabsList>
                  </Tabs>
                </div>
                <CodeBlock
                  label="cURL"
                  :code="displayCurl"
                  :copy-value="actualCurl"
                  :copy-tip="revealToken ? undefined : t('settings.webhook.copiedReal')"
                />
              </div>
              <template #help>
                <i18n-t keypath="settings.webhook.exampleHelp">
                  <template #taskId><code>{taskId}</code></template>
                  <template #result><code>{"runId": 123}</code></template>
                </i18n-t>
              </template>
            </FormItem>
          </CardContent>
        </Card>

        <!-- Tab 3: 备份与迁移 -->
        <Card v-else-if="activeTab === 'backup'">
          <CardHeader class="border-b">
            <CardTitle class="flex items-center gap-2">
              <DatabaseBackup class="text-primary size-4 shrink-0" />{{ t('settings.backup.title') }}
            </CardTitle>
            <CardDescription>{{ t('settings.backup.description') }}</CardDescription>
          </CardHeader>
          <CardContent class="grid grid-cols-1 gap-3">
            <Alert class="border-warning/40 bg-warning/5">
              <ShieldAlert class="text-warning!" />
              <AlertDescription>
                <i18n-t keypath="settings.backup.warning">
                  <template #credentials><strong class="text-foreground">{{ t('settings.backup.plaintext') }}</strong></template>
                </i18n-t>
              </AlertDescription>
            </Alert>

            <div class="divide-y rounded-lg border">
              <!-- 导出备份 -->
              <div class="flex flex-wrap items-center justify-between gap-3 p-3.5">
                <div class="flex min-w-0 flex-1 items-start gap-3">
                  <div class="bg-primary/10 text-primary flex size-9 shrink-0 items-center justify-center rounded-lg">
                    <Download class="size-4" />
                  </div>
                  <div class="min-w-0">
                    <div class="text-sm font-medium">{{ t('settings.backup.download') }}</div>
                    <p class="text-muted-foreground mt-0.5 text-xs">{{ t('settings.backup.exportScope') }}</p>
                  </div>
                </div>
                <Button variant="outline" size="sm" class="shrink-0" :disabled="downloading" @click="downloadBackup">
                  <Loader2 v-if="downloading" class="animate-spin" /><Download v-else />{{ t('settings.backup.download') }}
                </Button>
              </div>

              <!-- 从备份恢复 -->
              <div class="flex flex-wrap items-center justify-between gap-3 p-3.5">
                <div class="flex min-w-0 flex-1 items-start gap-3">
                  <div class="bg-destructive/10 text-destructive flex size-9 shrink-0 items-center justify-center rounded-lg">
                    <Upload class="size-4" />
                  </div>
                  <div class="min-w-0">
                    <div class="text-sm font-medium">{{ t('settings.backup.restore') }}</div>
                    <p class="text-muted-foreground mt-0.5 text-xs">{{ t('settings.backup.restoreHint') }}</p>
                  </div>
                </div>
                <Button
                  variant="outline"
                  size="sm"
                  class="text-destructive hover:text-destructive shrink-0"
                  :disabled="restoring"
                  @click="fileInput?.click()"
                >
                  <Loader2 v-if="restoring" class="animate-spin" /><Upload v-else />{{ t('settings.backup.restore') }}
                </Button>
                <input ref="fileInput" type="file" accept=".json,application/json" class="hidden" @change="onFile" />
              </div>

              <!-- v1 旧版导入 -->
              <div class="flex flex-wrap items-center justify-between gap-3 p-3.5">
                <div class="flex min-w-0 flex-1 items-start gap-3">
                  <div class="bg-muted text-muted-foreground flex size-9 shrink-0 items-center justify-center rounded-lg">
                    <FileInput class="size-4" />
                  </div>
                  <div class="min-w-0">
                    <div class="text-sm font-medium">{{ t('settings.backup.legacyTitle') }}</div>
                    <p class="text-muted-foreground mt-0.5 text-xs">{{ t('settings.backup.legacyHint') }}</p>
                  </div>
                </div>
                <Button variant="outline" size="sm" class="shrink-0" @click="router.push('/import/legacy')">
                  {{ t('settings.backup.legacyLink') }}<ArrowRight />
                </Button>
              </div>
            </div>

            <div class="bg-muted/30 text-muted-foreground flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3.5 py-2.5 text-xs">
              <div class="flex min-w-0 items-center gap-2">
                <Info class="size-3.5 shrink-0" />
                <span>
                  <i18n-t keypath="settings.backup.fullMigrateHint">
                    <template #dir><code class="text-foreground">data/</code></template>
                    <template #key><code class="text-foreground">secret.key</code></template>
                  </i18n-t>
                </span>
              </div>
              <InlineLink to="/help#backup" class="shrink-0">{{ t('settings.backup.viewGuide') }}</InlineLink>
            </div>
          </CardContent>
        </Card>

        <!-- Tab 4: 系统与更新 -->
        <template v-else-if="activeTab === 'system'">
          <Card>
            <CardContent class="grid grid-cols-1 gap-4">
              <!-- 版本 Hero -->
              <div class="flex flex-wrap items-center justify-between gap-3">
                <div class="flex min-w-0 items-center gap-3">
                  <div class="bg-primary/10 text-primary flex size-10 shrink-0 items-center justify-center rounded-xl">
                    <Server class="size-5" />
                  </div>
                  <div class="min-w-0">
                    <div class="flex flex-wrap items-center gap-2">
                      <span class="text-base font-semibold tracking-tight wrap-anywhere">
                        {{ !info ? 'cfst-ddns' : info.version === 'dev' ? t('settings.system.devBuild') : info.version }}
                      </span>
                      <ToneBadge v-if="update.info?.channel === 'nightly'" tone="warning">Nightly</ToneBadge>
                      <ToneBadge v-else-if="update.info?.channel === 'dev'" tone="neutral">Dev</ToneBadge>
                      <ToneBadge v-else-if="update.info?.channel === 'release'" tone="success">Release</ToneBadge>
                    </div>
                    <div class="mt-0.5 flex flex-wrap items-center gap-1.5 text-xs">
                      <template v-if="update.info?.channel === 'dev'">
                        <span class="text-muted-foreground">{{ t('settings.system.updateDev') }}</span>
                      </template>
                      <template v-else-if="update.info?.available">
                        <CircleArrowUp class="text-primary size-3.5 shrink-0" />
                        <span class="text-primary font-medium">{{ t('settings.system.updateAvailable', { version: update.info.latest }) }}</span>
                      </template>
                      <template v-else-if="update.info?.error">
                        <CircleX class="text-destructive size-3.5 shrink-0" />
                        <span class="text-destructive">{{ t('settings.system.updateFailed') }}</span>
                        <span class="text-muted-foreground wrap-anywhere">{{ update.info.error }}</span>
                      </template>
                      <template v-else-if="update.info?.checkedAt">
                        <CircleCheck class="text-success size-3.5 shrink-0" />
                        <span class="text-muted-foreground">{{ t('settings.system.upToDate') }} · {{ t('settings.system.checkedAt', { time: fromNow(update.info.checkedAt) }) }}</span>
                      </template>
                      <template v-else>
                        <span class="text-muted-foreground">{{ t('settings.system.notChecked') }}</span>
                      </template>
                    </div>
                  </div>
                </div>
                <Button v-if="update.info?.channel !== 'dev'" variant="outline" size="sm" :disabled="update.checking" @click="checkNow">
                  <RefreshCw :class="update.checking && 'animate-spin'" />{{ t('settings.system.checkNow') }}
                </Button>
              </div>

              <!-- 新版本横幅 -->
              <div
                v-if="update.info?.available"
                class="border-primary/35 bg-primary/5 flex flex-wrap items-center justify-between gap-3 rounded-lg border px-3.5 py-2.5 text-sm"
              >
                <div class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
                  <CircleArrowUp class="text-primary size-4 shrink-0" />
                  <span class="font-medium">{{ t('settings.system.updateAvailable', { version: update.info.latest }) }}</span>
                  <span v-if="update.info.publishedAt" class="text-muted-foreground text-xs">{{ t('settings.system.publishedAt', { time: fromNow(update.info.publishedAt) }) }}</span>
                </div>
                <Button v-if="update.info.url" size="sm" variant="outline" as-child>
                  <a :href="update.info.url" target="_blank" rel="noopener">
                    <ExternalLink />{{ t('settings.system.releaseNotes') }}
                  </a>
                </Button>
              </div>

              <!-- 自动检查更新开关 -->
              <div class="rounded-lg border">
                <SettingRow :label="t('settings.system.updateCheck')" :description="t('settings.system.updateCheckHelp')">
                  <Switch :model-value="settings?.updateCheck ?? true" :disabled="!settings || updateSaving" @update:model-value="toggleUpdateCheck" />
                </SettingRow>
              </div>

              <!-- 对称 2x2 构建信息 + 运行环境 -->
              <Skeleton v-if="!info" class="h-36" />
              <template v-else>
                <div class="grid grid-cols-1 gap-3 md:grid-cols-2">
                  <!-- 构建信息 -->
                  <div class="rounded-lg border p-3.5">
                    <div class="mb-3 flex items-center gap-1.5 text-xs font-medium">
                      <Package class="text-primary size-3.5" />{{ t('settings.system.buildGroup') }}
                    </div>
                    <dl class="grid grid-cols-2 gap-x-4 gap-y-3 text-sm">
                      <div class="min-w-0">
                        <dt class="text-muted-foreground flex items-center gap-1 text-xs"><Tag class="size-3" />{{ t('settings.system.version') }}</dt>
                        <dd class="mt-0.5 truncate font-mono text-code" :title="info.version">{{ info.version === 'dev' ? t('settings.system.devBuild') : info.version }}</dd>
                      </div>
                      <div class="min-w-0">
                        <dt class="text-muted-foreground flex items-center gap-1 text-xs"><GitCommitHorizontal class="size-3" />{{ t('settings.system.commit') }}</dt>
                        <dd class="mt-0.5 truncate font-mono text-code">
                          <InlineLink v-if="commitUrl" :href="commitUrl">{{ info.commit }}</InlineLink>
                          <template v-else>{{ info.commit && info.commit !== 'none' ? info.commit : '-' }}</template>
                        </dd>
                      </div>
                      <div class="min-w-0">
                        <dt class="text-muted-foreground flex items-center gap-1 text-xs"><Hammer class="size-3" />{{ t('settings.system.build') }}</dt>
                        <dd class="mt-0.5 truncate font-mono text-code">
                          <InlineLink v-if="runUrl" :href="runUrl">#{{ info.buildId || info.runId }}</InlineLink>
                          <template v-else>{{ info.buildId ? `#${info.buildId}` : '-' }}</template>
                        </dd>
                      </div>
                      <div class="min-w-0">
                        <dt class="text-muted-foreground flex items-center gap-1 text-xs"><Clock class="size-3" />{{ t('settings.system.buildTime') }}</dt>
                        <dd class="mt-0.5 text-xs tabular-nums">{{ fmtTime(info.buildTime) }}</dd>
                      </div>
                    </dl>
                  </div>

                  <!-- 运行环境 -->
                  <div class="rounded-lg border p-3.5">
                    <div class="mb-3 flex items-center gap-1.5 text-xs font-medium">
                      <Cpu class="text-primary size-3.5" />{{ t('settings.system.runtimeGroup') }}
                    </div>
                    <dl class="grid grid-cols-2 gap-x-4 gap-y-3 text-sm">
                      <div class="min-w-0">
                        <dt class="text-muted-foreground flex items-center gap-1 text-xs"><Code2 class="size-3" />{{ t('settings.system.goVersion') }}</dt>
                        <dd class="mt-0.5 truncate font-mono text-code">{{ info.goVersion }}</dd>
                      </div>
                      <div class="min-w-0">
                        <dt class="text-muted-foreground flex items-center gap-1 text-xs"><Monitor class="size-3" />{{ t('settings.system.platform') }}</dt>
                        <dd class="mt-0.5 truncate font-mono text-code">{{ info.os }}/{{ info.arch }}</dd>
                      </div>
                      <div class="min-w-0">
                        <dt class="text-muted-foreground flex items-center gap-1 text-xs"><Globe class="size-3" />{{ t('settings.system.timezone') }}</dt>
                        <dd class="mt-0.5 truncate text-xs">{{ info.timezone }}</dd>
                      </div>
                      <div class="min-w-0">
                        <dt class="text-muted-foreground flex items-center gap-1 text-xs"><Timer class="size-3" />{{ t('settings.system.startedAt') }}</dt>
                        <dd class="mt-0.5 text-xs tabular-nums" :title="fmtTime(info.startedAt)">
                          {{ fromNow(info.startedAt) }}
                        </dd>
                      </div>
                    </dl>
                  </div>
                </div>

                <!-- 数据目录与诊断信息 -->
                <div class="bg-muted/30 flex flex-wrap items-center justify-between gap-3 rounded-lg border px-3.5 py-2.5">
                  <div class="min-w-0 flex-1">
                    <div class="text-muted-foreground flex items-center gap-1.5 text-xs">
                      <FolderOpen class="size-3.5 shrink-0" />{{ t('settings.system.dataDir') }}
                    </div>
                    <div class="mt-0.5"><CopyText :text="info.dataDir" /></div>
                  </div>
                  <Button variant="outline" size="sm" class="shrink-0" @click="copyDiagnostic">
                    <ClipboardCopy />{{ t('settings.system.copyDiagnostic') }}
                  </Button>
                </div>
              </template>
            </CardContent>
          </Card>
        </template>
      </div>
    </div>

    <ChangePasswordDialog v-model="pwdOpen" />

    <!-- GitHub 镜像测速弹窗 -->
    <Dialog v-model:open="mirrorOpen">
      <DialogContent class="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{{ t('cfst.mirror.title') }}</DialogTitle>
          <DialogDescription>{{ t('cfst.mirror.description') }}</DialogDescription>
        </DialogHeader>
        <MirrorPicker @selected="onMirrorSelected" />
      </DialogContent>
    </Dialog>
  </div>
</template>
