<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { toast } from 'vue-sonner'
import {
  ArrowLeft,
  Bell,
  ChevronRight,
  CircleX,
  ClipboardList,
  Gauge,
  Globe,
  HeartPulse,
  Loader2,
  Plus,
  Power,
  Save,
  Search,
  Settings2,
  ShieldCheck,
  SlidersHorizontal,
  Trash2,
  TriangleAlert,
  UserRoundKey,
} from '@lucide/vue'
import { accountsApi, notifiersApi, tasksApi } from '@/api'
import type { Account, DNSRecord, IPType, Notifier, NotifyEvent, SpeedTestConfig, Target, Task, TaskInput, TaskNotifyEvent, TaskNotifyMode, VerifyMode } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle, CardAction } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import BrandIcon from '@/components/BrandIcon.vue'
import CronInput from '@/components/CronInput.vue'
import EmptyState from '@/components/EmptyState.vue'
import HealthHistory from '@/components/HealthHistory.vue'
import FormItem from '@/components/FormItem.vue'
import NotifyEventPicker from '@/components/NotifyEventPicker.vue'
import NumInput from '@/components/NumInput.vue'
import SettingRow from '@/components/SettingRow.vue'
import SuggestInput from '@/components/SuggestInput.vue'
import ToneBadge from '@/components/ToneBadge.vue'
import { confirm } from '@/composables/useConfirm'
import { useMetaStore } from '@/stores/meta'
import { describeCron } from '@/utils/cron'
import { fmtTime, fromNow, ipTypeLabel } from '@/utils/format'
import { DEFAULT_NOTIFIER_EVENTS, TASK_NOTIFY_EVENTS, normalizeHealthCheck, normalizeTaskNotify, normalizeVerify, notifierEffectiveEvents } from '@/api/types'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const meta = useMetaStore()

const taskId = computed(() => (route.params.id ? Number(route.params.id) : 0))
const isNew = computed(() => !taskId.value)

const loading = ref(true)
const loadFailed = ref(false)
const saving = ref(false)
const accounts = ref<Account[]>([])
const notifiers = ref<Notifier[]>([])
const advancedOpen = ref(false)
const nextRuns = ref<string[]>([])
const healthState = ref<Task['healthStatus']>()
const healthNextRunAt = ref<string | null>(null)

const DEFAULT_SPEED: SpeedTestConfig = {
  threads: 200,
  pingTimes: 4,
  downloadCount: 10,
  downloadTime: 10,
  port: 443,
  url: '',
  httping: false,
  httpingCode: 0,
  cfColo: '',
  maxLatency: 9999,
  minLatency: 0,
  maxLossRate: 1,
  minSpeed: 0,
  downloadBudgetMinutes: 30,
  disableDownload: false,
  allIP: false,
  ipSource: 'default',
  ipv4Ranges: '',
  ipv6Ranges: '',
  extraArgs: '',
  networkMode: 'direct',
}

const form = reactive<TaskInput>({
  name: '',
  enabled: true,
  cron: '',
  ipType: 'v4',
  speedTest: { ...DEFAULT_SPEED },
  healthCheck: normalizeHealthCheck(),
  verify: normalizeVerify(),
  notify: normalizeTaskNotify(),
  update: { recordCount: 1, skipUnchanged: true },
  targets: [],
  notifierIds: [],
})

let snapshot = ''
const snap = () => JSON.stringify(form)

// ---------- 加载 ----------
async function load() {
  loading.value = true
  loadFailed.value = false
  try {
    const [task, accs, nts] = await Promise.all([
      isNew.value ? tasksApi.defaults() : tasksApi.get(taskId.value),
      accountsApi.list(),
      notifiersApi.list(),
      meta.loadProviders().catch(() => {}),
      meta.loadNotifiers().catch(() => {}),
    ])
    accounts.value = accs ?? []
    notifiers.value = nts ?? []
    form.name = task.name ?? ''
    form.enabled = task.enabled ?? true
    form.cron = task.cron ?? ''
    form.ipType = task.ipType || 'v4'
    form.speedTest = { ...DEFAULT_SPEED, ...(task.speedTest ?? {}) }
    if (!form.speedTest.downloadBudgetMinutes || form.speedTest.downloadBudgetMinutes <= 0) {
      form.speedTest.downloadBudgetMinutes = DEFAULT_SPEED.downloadBudgetMinutes
    }
    form.healthCheck = normalizeHealthCheck(task.healthCheck)
    form.verify = normalizeVerify(task.verify)
    form.notify = normalizeTaskNotify(task.notify)
    healthState.value = task.healthStatus
    healthNextRunAt.value = task.healthNextRunAt ?? null
    form.update = Object.assign({ recordCount: 1, skipUnchanged: true }, task.update ?? {})
    form.targets = (task.targets ?? []).map((t) => ({ ...newTarget(), ...t }))
    form.notifierIds = [...(task.notifierIds ?? [])]
    if (isNew.value && !form.targets.length && accounts.value.length) form.targets.push(newTarget())
    form.targets.forEach((t) => t.accountId && loadDomains(t.accountId))
    advancedOpen.value = !!form.speedTest.extraArgs
    snapshot = snap()
  } catch {
    loadFailed.value = true
  } finally {
    loading.value = false
  }
}

onMounted(load)

onBeforeRouteLeave(async () => {
  if (loading.value || loadFailed.value || saving.value || snap() === snapshot) return true
  return confirm({ title: t('tasks.edit.leaveTitle'), description: t('tasks.edit.leaveDesc'), confirmText: t('tasks.edit.leave'), destructive: true })
})

// ---------- 目标记录 ----------
function newTarget(): Target {
  const acc = accounts.value[0]
  return {
    accountId: acc?.id ?? 0,
    domain: '',
    rr: '',
    ttl: acc?.provider === 'cloudflare' ? 1 : 600,
    proxied: false,
    line: '',
  }
}

function addTarget() {
  const t = newTarget()
  form.targets.push(t)
  if (t.accountId) loadDomains(t.accountId)
}

const accountById = (id: number) => accounts.value.find((a) => a.id === id)
const isCloudflare = (id: number) => accountById(id)?.provider === 'cloudflare'

function onAccountChange(t: Target, v: unknown) {
  t.accountId = Number(v)
  if (isCloudflare(t.accountId)) {
    t.line = ''
  } else {
    t.proxied = false
    if (t.ttl === 1) t.ttl = 600
  }
  if (t.accountId) loadDomains(t.accountId)
}

function fqdn(t: Target) {
  const d = t.domain.trim().replace(/\.$/, '')
  const rr = t.rr.trim()
  if (!d) return ''
  if (!rr || rr === '@') return d
  return `${rr}.${d}`
}

const domains = reactive<Record<number, { loading: boolean; list: string[]; failed: boolean }>>({})

async function loadDomains(accountId: number) {
  const cur = domains[accountId]
  if (cur && (cur.loading || cur.list.length || cur.failed)) return
  domains[accountId] = { loading: true, list: [], failed: false }
  try {
    domains[accountId] = { loading: false, list: (await accountsApi.domains(accountId)) ?? [], failed: false }
  } catch {
    domains[accountId] = { loading: false, list: [], failed: true }
  }
}

const rec = reactive({ open: false, loading: false, title: '', records: [] as DNSRecord[], error: false })

async function viewRecords(tg: Target) {
  if (!tg.accountId || !tg.domain.trim()) {
    toast.warning(t('tasks.edit.pickAccountFirst'))
    return
  }
  Object.assign(rec, { open: true, loading: true, records: [], error: false, title: fqdn(tg) || tg.domain })
  try {
    rec.records = (await accountsApi.records(tg.accountId, tg.domain.trim(), tg.rr.trim() || undefined)) ?? []
  } catch {
    rec.error = true
  } finally {
    rec.loading = false
  }
}

// ---------- 其他 ----------
const showV4 = computed(() => form.ipType === 'v4' || form.ipType === 'both')
const showV6 = computed(() => form.ipType === 'v6' || form.ipType === 'both')

function setIpType(v: unknown) {
  form.ipType = (v as IPType) || 'v4'
}

function toggleNotifier(id: number, on: boolean) {
  const s = new Set(form.notifierIds)
  if (on) s.add(id)
  else s.delete(id)
  form.notifierIds = [...s]
}

function notifierSummary(nt: Notifier) {
  const taskEvents = notifierEffectiveEvents(nt).filter((ev) => ev !== 'update_available')
  const parts = [meta.notifierName(nt.type)]
  parts.push(taskEvents.length ? t('tasks.edit.notifierEventCount', { n: taskEvents.length }) : t('notifiers.never'))
  if (!nt.enabled) parts.push(t('common.disabled'))
  return parts.join(' · ')
}

function setNotifyMode(v: unknown) {
  const mode: TaskNotifyMode = v === 'custom' ? 'custom' : 'channel'
  form.notify.mode = mode
  if (mode === 'custom' && form.notify.events.length === 0) {
    const union = new Set<TaskNotifyEvent>()
    for (const nt of notifiers.value) {
      if (!form.notifierIds.includes(nt.id)) continue
      for (const ev of notifierEffectiveEvents(nt)) {
        if (ev !== 'update_available') union.add(ev)
      }
    }
    const seed = union.size
      ? TASK_NOTIFY_EVENTS.filter((ev) => union.has(ev))
      : DEFAULT_NOTIFIER_EVENTS.filter((ev): ev is TaskNotifyEvent => ev !== 'update_available')
    form.notify.events = [...seed]
  }
}

function setTaskNotifyEvents(events: NotifyEvent[]) {
  form.notify.events = events.filter((ev): ev is TaskNotifyEvent => ev !== 'update_available')
}

const taskDedupMode = computed<'inherit' | 'on' | 'off'>(() => {
  if (form.notify.deduplicateFailures === true) return 'on'
  if (form.notify.deduplicateFailures === false) return 'off'
  return 'inherit'
})

function setTaskDedupMode(v: unknown) {
  if (v === 'on') form.notify.deduplicateFailures = true
  else if (v === 'off') form.notify.deduplicateFailures = false
  else form.notify.deduplicateFailures = null
}

/** 经代理测速时后端强制 HTTPing */
const isProxy = computed(() => form.speedTest.networkMode === 'proxy')

/** 摘要：将写入的记录（按 IP 类型展开为 A / AAAA） */
const summaryRecords = computed(() => {
  const types = form.ipType === 'both' ? ['A', 'AAAA'] : form.ipType === 'v6' ? ['AAAA'] : ['A']
  const out: { key: string; type: string; fqdn: string }[] = []
  form.targets.forEach((t, i) => {
    const f = fqdn(t)
    if (f) for (const ty of types) out.push({ key: `${i}-${ty}`, type: ty, fqdn: f })
  })
  return out
})


// ---------- 保存 ----------
function validate(): string {
  if (!form.name.trim()) return t('tasks.edit.v.name')
  if (!form.targets.length) return t('tasks.edit.v.targets')
  for (const [i, tg] of form.targets.entries()) {
    const n = i + 1
    if (!tg.accountId) return t('tasks.edit.v.account', { n })
    if (!tg.domain.trim()) return t('tasks.edit.v.domain', { n })
    if (!tg.rr.trim()) return t('tasks.edit.v.rr', { n })
  }
  if (form.update.recordCount < 1 || form.update.recordCount > 10) return t('tasks.edit.v.recordCount')
  if (!form.speedTest.disableDownload && form.speedTest.downloadBudgetMinutes !== undefined) {
    if (
      !Number.isFinite(form.speedTest.downloadBudgetMinutes) ||
      !Number.isInteger(form.speedTest.downloadBudgetMinutes) ||
      form.speedTest.downloadBudgetMinutes < 1 ||
      form.speedTest.downloadBudgetMinutes > 90
    ) {
      return t('tasks.edit.v.downloadBudget')
    }
  }
  if (form.speedTest.ipSource === 'custom') {
    if (showV4.value && !form.speedTest.ipv4Ranges.trim()) return t('tasks.edit.v.ipv4Ranges')
    if (showV6.value && !form.speedTest.ipv6Ranges.trim()) return t('tasks.edit.v.ipv6Ranges')
  }
  if (form.healthCheck.enabled) {
    const hc = form.healthCheck
    if (!Number.isFinite(hc.intervalMinutes) || hc.intervalMinutes < 1 || hc.intervalMinutes > 1440) return t('tasks.edit.v.healthInterval')
    if (!Number.isFinite(hc.maxLatency) || hc.maxLatency < 0 || !Number.isFinite(hc.minSpeed) || hc.minSpeed < 0) return t('tasks.edit.v.healthThreshold')
    if (hc.maxLatency <= 0 && hc.minSpeed <= 0 && !form.verify.enabled) return t('health.config.thresholdRequired')
    if (!Number.isFinite(hc.consecutiveFailures) || hc.consecutiveFailures < 1 || hc.consecutiveFailures > 20) return t('tasks.edit.v.healthFailures')
    if (!Number.isFinite(hc.cooldownMinutes) || hc.cooldownMinutes < 0 || hc.cooldownMinutes > 10080) return t('tasks.edit.v.healthCooldown')
  }
  if (form.verify.enabled) {
    const v = form.verify
    const host = v.host.trim()
    if (!host) return t('verify.v.hostRequired')
    if (host.includes('://') || /[:/\s]/.test(host)) return t('verify.v.hostInvalid')
    if (v.mode !== 'tls' && /\s/.test(v.path.trim())) return t('verify.v.pathInvalid')
    if (!Number.isFinite(v.port) || v.port < 0 || v.port > 65535) return t('verify.v.port')
    if (!Number.isFinite(v.timeoutSeconds) || v.timeoutSeconds < 1 || v.timeoutSeconds > 30) return t('verify.v.timeout')
    if (!Number.isFinite(v.maxCandidates) || v.maxCandidates < 1 || v.maxCandidates > 50) return t('verify.v.maxCandidates')
    if (!Number.isFinite(v.concurrency) || v.concurrency < 1 || v.concurrency > 10) return t('verify.v.concurrency')
    const rawStatus = v.expectStatus.trim()
    if (rawStatus) {
      const codes = rawStatus.split(/[,\s，]+/).filter(Boolean)
      if (!codes.length || codes.some((c) => !/^\d+$/.test(c) || Number(c) < 100 || Number(c) > 599)) {
        return t('verify.v.expectStatus')
      }
    }
  }
  return ''
}

const n = (v: number | undefined, d: number) => (typeof v === 'number' && Number.isFinite(v) ? v : d)

async function save() {
  const err = validate()
  if (err) {
    toast.warning(err)
    return
  }
  const st = form.speedTest
  const body: TaskInput = {
    name: form.name.trim(),
    enabled: form.enabled,
    cron: form.cron.trim(),
    ipType: form.ipType,
    speedTest: {
      ...st,
      threads: n(st.threads, DEFAULT_SPEED.threads),
      pingTimes: n(st.pingTimes, DEFAULT_SPEED.pingTimes),
      downloadCount: n(st.downloadCount, DEFAULT_SPEED.downloadCount),
      downloadTime: n(st.downloadTime, DEFAULT_SPEED.downloadTime),
      port: n(st.port, DEFAULT_SPEED.port),
      httping: st.httping || st.networkMode === 'proxy',
      httpingCode: n(st.httpingCode, 0),
      maxLatency: n(st.maxLatency, DEFAULT_SPEED.maxLatency),
      minLatency: n(st.minLatency, 0),
      maxLossRate: n(st.maxLossRate, 1),
      minSpeed: n(st.minSpeed, 0),
      downloadBudgetMinutes:
        typeof st.downloadBudgetMinutes === 'number' &&
        Number.isInteger(st.downloadBudgetMinutes) &&
        st.downloadBudgetMinutes >= 1 &&
        st.downloadBudgetMinutes <= 90
          ? st.downloadBudgetMinutes
          : DEFAULT_SPEED.downloadBudgetMinutes,
    },
    healthCheck: {
      enabled: !!form.healthCheck.enabled,
      intervalMinutes: n(form.healthCheck.intervalMinutes, 10),
      maxLatency: n(form.healthCheck.maxLatency, 0),
      minSpeed: n(form.healthCheck.minSpeed, 0),
      consecutiveFailures: n(form.healthCheck.consecutiveFailures, 3),
      cooldownMinutes: n(form.healthCheck.cooldownMinutes, 30),
    },
    verify: {
      enabled: !!form.verify.enabled,
      mode: (form.verify.mode as VerifyMode) || 'websocket',
      host: form.verify.host.trim(),
      port: n(form.verify.port, 0),
      path: form.verify.path.trim() || '/',
      expectStatus: form.verify.expectStatus.trim(),
      insecure: !!form.verify.insecure,
      timeoutSeconds: n(form.verify.timeoutSeconds, 5),
      maxCandidates: n(form.verify.maxCandidates, 15),
      concurrency: n(form.verify.concurrency, 5),
    },
    notify: {
      mode: form.notify.mode === 'custom' ? 'custom' : 'channel',
      events: [...form.notify.events],
      deduplicateFailures: form.notify.mode === 'custom' ? (form.notify.deduplicateFailures ?? null) : null,
    },
    update: { recordCount: n(form.update.recordCount, 1), skipUnchanged: form.update.skipUnchanged },
    targets: form.targets.map((t) => ({
      accountId: t.accountId,
      domain: t.domain.trim().replace(/\.$/, ''),
      rr: t.rr.trim(),
      ttl: n(t.ttl, 600),
      proxied: isCloudflare(t.accountId) ? t.proxied : false,
      line: isCloudflare(t.accountId) ? '' : t.line.trim(),
    })),
    notifierIds: [...form.notifierIds],
  }
  saving.value = true
  try {
    if (isNew.value) await tasksApi.create(body)
    else await tasksApi.update(taskId.value, body)
    toast.success(t('tasks.edit.saved'))
    snapshot = snap()
    router.push('/tasks')
  } catch {
    /* 已提示 */
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="mx-auto w-full max-w-[1320px]">
    <!-- 页头：返回、标题、启用开关（取消 / 保存只在吸底栏） -->
    <div class="mb-4 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div class="flex min-w-0 items-start gap-2 sm:items-center sm:gap-3">
        <Button
          variant="ghost"
          size="icon"
          class="mt-0.5 size-8 shrink-0 sm:mt-0"
          :aria-label="$t('common.back')"
          :title="$t('common.back')"
          @click="router.push('/tasks')"
        >
          <ArrowLeft />
        </Button>
        <div class="min-w-0 flex-1">
          <h1 class="page-title line-clamp-2 wrap-anywhere sm:line-clamp-none sm:truncate" :title="isNew ? $t('tasks.newTask') : form.name || $t('tasks.edit.editTitle')">
            {{ isNew ? $t('tasks.newTask') : form.name || $t('tasks.edit.editTitle') }}
          </h1>
          <p class="text-muted-foreground mt-0.5">{{ $t('tasks.edit.subtitle') }}</p>
        </div>
      </div>
      <label
        v-if="!loading && !loadFailed"
        class="bg-card ml-10 flex h-9 shrink-0 cursor-pointer items-center gap-2.5 self-start rounded-lg border px-3 text-sm font-medium select-none sm:ml-0 sm:self-auto"
      >
        <Power :class="['size-3.5', form.enabled ? 'text-success' : 'text-muted-foreground']" />
        <span>{{ form.enabled ? $t('common.enabled') : $t('common.disabled') }}</span>
        <Switch v-model="form.enabled" />
      </label>
    </div>

    <div v-if="loading" class="grid grid-cols-1 max-w-5xl gap-4">
      <Skeleton v-for="i in 4" :key="i" class="h-40 rounded-xl" />
    </div>

    <EmptyState v-else-if="loadFailed" :icon="CircleX" :title="$t('tasks.edit.loadFailed')" :description="$t('tasks.edit.loadFailedDesc')">
      <Button variant="outline" size="sm" @click="load">{{ $t('common.retry') }}</Button>
    </EmptyState>

    <div v-else class="grid grid-cols-1 items-start gap-4 xl:grid-cols-[minmax(0,1fr)_280px]">
      <form class="grid grid-cols-1 min-w-0 gap-4" @submit.prevent="save">
        <!-- 基本信息 -->
        <Card>
          <CardHeader>
            <CardTitle class="flex items-center gap-2"><Settings2 class="text-muted-foreground size-4" />{{ $t('tasks.edit.basic') }}</CardTitle>
          </CardHeader>
          <CardContent class="grid grid-cols-1 gap-x-4 gap-y-3 md:grid-cols-3">
            <FormItem :label="$t('tasks.edit.name')" required for="name" class="md:col-span-2">
              <Input id="name" v-model="form.name" maxlength="64" :placeholder="$t('tasks.edit.namePlaceholder')" />
            </FormItem>
            <FormItem :label="$t('tasks.ipType')" :help="$t('tasks.edit.ipTypeHelp')">
              <Tabs :model-value="form.ipType" @update:model-value="setIpType">
                <TabsList class="h-9 w-full">
                  <TabsTrigger value="v4">IPv4</TabsTrigger>
                  <TabsTrigger value="v6">IPv6</TabsTrigger>
                  <TabsTrigger value="both">{{ $t('tasks.edit.dualStack') }}</TabsTrigger>
                </TabsList>
              </Tabs>
            </FormItem>
            <FormItem :label="$t('tasks.schedule')" class="md:col-span-3">
              <CronInput v-model="form.cron" @next="nextRuns = $event" />
            </FormItem>
          </CardContent>
        </Card>

        <!-- 健康检查 -->
        <Card>
          <CardHeader :class="form.healthCheck.enabled ? 'border-b' : ''">
            <CardTitle class="flex items-center gap-2"><HeartPulse class="text-muted-foreground size-4" />{{ $t('health.config.title') }}</CardTitle>
            <CardDescription>{{ $t('health.config.description') }}</CardDescription>
            <CardAction class="self-center">
              <Switch v-model="form.healthCheck.enabled" :aria-label="$t('health.config.enabled')" />
            </CardAction>
          </CardHeader>
          <CardContent v-if="form.healthCheck.enabled" class="grid grid-cols-1 gap-4">
            <div class="grid grid-cols-1 gap-x-4 gap-y-3 sm:grid-cols-2 lg:grid-cols-3">
              <FormItem :label="$t('health.config.interval')" :help="$t('health.config.intervalHelp')">
                <NumInput v-model="form.healthCheck.intervalMinutes" :min="1" :max="1440" :suffix="$t('health.config.minutesUnit')" />
              </FormItem>
              <FormItem :label="$t('health.config.maxLatency')" :help="$t('health.config.maxLatencyHelp')">
                <NumInput v-model="form.healthCheck.maxLatency" :min="0" :max="999999" :step="1" :decimals="2" suffix="ms" />
              </FormItem>
              <FormItem :label="$t('health.config.minSpeed')" :help="$t('health.config.minSpeedHelp')">
                <NumInput v-model="form.healthCheck.minSpeed" :min="0" :max="999999" :step="0.5" :decimals="2" suffix="MB/s" />
              </FormItem>
              <FormItem :label="$t('health.config.failures')" :help="$t('health.config.failuresHelp')">
                <NumInput v-model="form.healthCheck.consecutiveFailures" :min="1" :max="20" />
              </FormItem>
              <FormItem :label="$t('health.config.cooldown')" :help="$t('health.config.cooldownHelp')">
                <NumInput v-model="form.healthCheck.cooldownMinutes" :min="0" :max="10080" :suffix="$t('health.config.minutesUnit')" />
              </FormItem>
            </div>
            <p class="text-muted-foreground flex items-start gap-1.5 text-xs">
              <TriangleAlert class="mt-0.5 size-3.5 shrink-0" />{{ $t('health.config.proxyNotice') }}
            </p>
          </CardContent>
        </Card>

        <!-- 协议验证 -->
        <Card>
          <CardHeader :class="form.verify.enabled ? 'border-b' : ''">
            <CardTitle class="flex items-center gap-2"><ShieldCheck class="text-muted-foreground size-4" />{{ $t('verify.config.title') }}</CardTitle>
            <CardDescription>{{ $t('verify.config.description') }}</CardDescription>
            <CardAction class="self-center">
              <Switch v-model="form.verify.enabled" :aria-label="$t('verify.config.enabled')" />
            </CardAction>
          </CardHeader>
          <CardContent v-if="form.verify.enabled" class="grid grid-cols-1 gap-4">
            <FormItem :label="$t('verify.config.mode')" :help="$t('verify.config.modeHelp')">
              <Tabs v-model="form.verify.mode">
                <TabsList class="h-8">
                  <TabsTrigger value="websocket" class="text-xs">WebSocket</TabsTrigger>
                  <TabsTrigger value="tls" class="text-xs">TLS</TabsTrigger>
                  <TabsTrigger value="http" class="text-xs">HTTP(S)</TabsTrigger>
                </TabsList>
              </Tabs>
            </FormItem>
            <div class="grid grid-cols-1 gap-x-4 gap-y-3 sm:grid-cols-2 lg:grid-cols-3">
              <FormItem :label="$t('verify.config.host')" required :help="$t('verify.config.hostHelp')">
                <Input v-model="form.verify.host" placeholder="cdn.example.com" />
              </FormItem>
              <FormItem :label="$t('verify.config.port')" :help="$t('verify.config.portHelp')">
                <NumInput v-model="form.verify.port" :min="0" :max="65535" />
              </FormItem>
              <template v-if="form.verify.mode !== 'tls'">
                <FormItem :label="$t('verify.config.path')" :help="$t('verify.config.pathHelp')">
                  <Input v-model="form.verify.path" placeholder="/ws" />
                </FormItem>
                <FormItem :label="$t('verify.config.expectStatus')" :help="$t('verify.config.expectStatusHelp')">
                  <Input v-model="form.verify.expectStatus" :placeholder="form.verify.mode === 'websocket' ? '101' : '200'" />
                </FormItem>
              </template>
              <FormItem :label="$t('verify.config.timeout')" :help="$t('verify.config.timeoutHelp')">
                <NumInput v-model="form.verify.timeoutSeconds" :min="1" :max="30" :suffix="$t('tasks.edit.secondsUnit')" />
              </FormItem>
              <FormItem :label="$t('verify.config.maxCandidates')" :help="$t('verify.config.maxCandidatesHelp')">
                <NumInput v-model="form.verify.maxCandidates" :min="1" :max="50" :suffix="$t('tasks.edit.ipUnit')" />
              </FormItem>
              <FormItem :label="$t('verify.config.concurrency')" :help="$t('verify.config.concurrencyHelp')">
                <NumInput v-model="form.verify.concurrency" :min="1" :max="10" />
              </FormItem>
            </div>
            <div class="divide-y rounded-lg border">
              <SettingRow :label="$t('verify.config.insecure')" :description="$t('verify.config.insecureDesc')">
                <Switch v-model="form.verify.insecure" />
              </SettingRow>
            </div>
            <p class="text-muted-foreground text-xs">
              {{ $t('verify.config.healthLinkNotice') }}
            </p>
          </CardContent>
        </Card>

        <!-- 测速参数 -->
        <Card>
          <CardHeader>
            <CardTitle class="flex items-center gap-2"><Gauge class="text-muted-foreground size-4" />{{ $t('tasks.edit.speedTest') }}</CardTitle>
            <CardDescription>{{ $t('tasks.edit.speedTestDesc') }}</CardDescription>
          </CardHeader>
          <CardContent class="grid grid-cols-1 gap-4">
            <!-- 测速网络 -->
            <section class="grid grid-cols-1 gap-2">
              <h4 class="text-muted-foreground text-xs font-medium">{{ $t('tasks.edit.networkSection') }}</h4>
              <div class="divide-y rounded-lg border">
                <SettingRow
                  :label="$t('tasks.edit.networkMode')"
                  :description="form.speedTest.networkMode === 'proxy' ? $t('tasks.edit.networkProxyDesc') : $t('tasks.edit.networkDirectDesc')"
                >
                  <Tabs v-model="form.speedTest.networkMode">
                    <TabsList class="h-8">
                      <TabsTrigger value="direct" class="text-xs">{{ $t('tasks.edit.networkDirect') }}</TabsTrigger>
                      <TabsTrigger value="proxy" class="text-xs">{{ $t('tasks.edit.networkProxy') }}</TabsTrigger>
                    </TabsList>
                  </Tabs>
                </SettingRow>
              </div>
            </section>

            <!-- 延迟测速 -->
            <section class="grid grid-cols-1 gap-2">
              <h4 class="text-muted-foreground text-xs font-medium">{{ $t('tasks.edit.latencyTest') }}</h4>
              <div class="grid grid-cols-1 gap-x-4 gap-y-3 sm:grid-cols-2 lg:grid-cols-4">
                <FormItem :label="$t('tasks.edit.threads')" flag="-n" :help="$t('tasks.edit.threadsHelp')"><NumInput v-model="form.speedTest.threads" :min="1" :max="1000" /></FormItem>
                <FormItem :label="$t('tasks.edit.pingTimes')" flag="-t" :help="$t('tasks.edit.pingTimesHelp')"><NumInput v-model="form.speedTest.pingTimes" :min="1" :max="100" :suffix="$t('tasks.edit.timesUnit')" /></FormItem>
                <FormItem :label="$t('tasks.edit.port')" flag="-tp" :help="$t('tasks.edit.portHelp')"><NumInput v-model="form.speedTest.port" :min="1" :max="65535" /></FormItem>
                <FormItem :label="$t('tasks.edit.maxLoss')" flag="-tlr" :help="$t('tasks.edit.maxLossHelp')">
                  <NumInput v-model="form.speedTest.maxLossRate" :min="0" :max="1" :step="0.05" :decimals="2" />
                </FormItem>
                <FormItem :label="$t('tasks.edit.maxLatency')" flag="-tl" :help="$t('tasks.edit.maxLatencyHelp')"><NumInput v-model="form.speedTest.maxLatency" :min="0" :max="9999" suffix="ms" /></FormItem>
                <FormItem :label="$t('tasks.edit.minLatency')" flag="-tll" :help="$t('tasks.edit.minLatencyHelp')"><NumInput v-model="form.speedTest.minLatency" :min="0" :max="9999" suffix="ms" /></FormItem>
              </div>
            </section>

            <!-- 下载测速 -->
            <section class="grid grid-cols-1 gap-2">
              <h4 class="text-muted-foreground text-xs font-medium">{{ $t('tasks.edit.downloadTest') }}</h4>
              <div class="divide-y rounded-lg border">
                <SettingRow :label="$t('tasks.edit.disableDownload')" flag="-dd" :description="$t('tasks.edit.disableDownloadDesc')">
                  <Switch v-model="form.speedTest.disableDownload" />
                </SettingRow>
              </div>
              <div v-if="!form.speedTest.disableDownload" class="grid grid-cols-1 gap-x-4 gap-y-3 sm:grid-cols-2 lg:grid-cols-4">
                <FormItem :label="$t('tasks.edit.downloadCount')" flag="-dn" :help="$t('tasks.edit.downloadCountHelp')"><NumInput v-model="form.speedTest.downloadCount" :min="1" :max="100" :suffix="$t('tasks.edit.ipUnit')" /></FormItem>
                <FormItem :label="$t('tasks.edit.downloadTime')" flag="-dt" :help="$t('tasks.edit.downloadTimeHelp')"><NumInput v-model="form.speedTest.downloadTime" :min="1" :max="120" :suffix="$t('tasks.edit.secondsUnit')" /></FormItem>
                <FormItem :label="$t('tasks.edit.minSpeed')" flag="-sl" :help="$t('tasks.edit.minSpeedHelp')">
                  <NumInput v-model="form.speedTest.minSpeed" :min="0" :step="0.5" :decimals="2" suffix="MB/s" />
                </FormItem>
                <FormItem :label="$t('tasks.edit.downloadBudget')" :help="$t('tasks.edit.downloadBudgetHelp')">
                  <NumInput v-model="form.speedTest.downloadBudgetMinutes" :min="1" :max="90" :suffix="$t('tasks.edit.minutesUnit')" />
                </FormItem>
              </div>
              <p
                v-if="!form.speedTest.disableDownload && form.speedTest.minSpeed > 0 && form.speedTest.maxLatency >= 9999"
                class="text-warning flex items-start gap-1 text-xs"
              >
                <TriangleAlert class="mt-0.5 size-3.5 shrink-0" />{{ $t('tasks.edit.minSpeedWarn') }}
              </p>
            </section>

            <!-- 测速地址与 HTTPing -->
            <section class="grid grid-cols-1 gap-2">
              <h4 class="text-muted-foreground text-xs font-medium">{{ $t('tasks.edit.urlSection') }}</h4>
              <FormItem :label="$t('tasks.edit.url')" flag="-url" :help="$t('tasks.edit.urlHelp')">
                <Input v-model="form.speedTest.url" :placeholder="$t('tasks.edit.urlPlaceholder')" class="font-mono" />
              </FormItem>
              <div class="divide-y rounded-lg border">
                <SettingRow
                  :label="$t('tasks.edit.httping')"
                  flag="-httping"
                  :description="isProxy ? $t('tasks.edit.httpingForced') : $t('tasks.edit.httpingDesc')"
                >
                  <Switch v-if="isProxy" :model-value="true" disabled />
                  <Switch v-else v-model="form.speedTest.httping" />
                </SettingRow>
              </div>
              <div v-if="form.speedTest.httping || isProxy" class="grid grid-cols-1 gap-x-4 gap-y-3 sm:grid-cols-2 lg:grid-cols-4">
                <FormItem :label="$t('tasks.edit.httpingCode')" flag="-httping-code" :help="$t('tasks.edit.httpingCodeHelp')"><NumInput v-model="form.speedTest.httpingCode" :min="0" :max="599" /></FormItem>
                <FormItem :label="$t('tasks.edit.cfColo')" flag="-cfcolo" :help="$t('tasks.edit.cfColoHelp')" class="lg:col-span-3">
                  <Input v-model="form.speedTest.cfColo" :placeholder="$t('tasks.edit.cfColoPlaceholder')" class="font-mono" />
                </FormItem>
              </div>
            </section>

            <!-- IP 来源 -->
            <section class="grid grid-cols-1 gap-2">
              <h4 class="text-muted-foreground text-xs font-medium">{{ $t('tasks.edit.ipSource') }}</h4>
              <div class="divide-y rounded-lg border">
                <SettingRow :label="$t('tasks.edit.allIP')" flag="-allip" :description="$t('tasks.edit.allIPDesc')">
                  <Switch v-model="form.speedTest.allIP" />
                </SettingRow>
                <SettingRow :label="$t('tasks.edit.ipRanges')" :description="form.speedTest.ipSource === 'custom' ? $t('tasks.edit.ipRangesCustomDesc') : $t('tasks.edit.ipRangesDefaultDesc')">
                  <Tabs v-model="form.speedTest.ipSource">
                    <TabsList class="h-8">
                      <TabsTrigger value="default" class="text-xs">{{ $t('tasks.edit.defaultFile') }}</TabsTrigger>
                      <TabsTrigger value="custom" class="text-xs">{{ $t('tasks.edit.custom') }}</TabsTrigger>
                    </TabsList>
                  </Tabs>
                </SettingRow>
              </div>
              <div v-if="form.speedTest.ipSource === 'custom'" :class="['grid grid-cols-1 gap-x-4 gap-y-3', showV4 && showV6 && 'md:grid-cols-2']">
                <FormItem v-if="showV4" :label="$t('tasks.edit.ipv4Ranges')" :help="$t('tasks.edit.rangesHelp')">
                  <Textarea v-model="form.speedTest.ipv4Ranges" class="text-code min-h-24 font-mono" placeholder="173.245.48.0/20&#10;104.16.0.0/13" />
                </FormItem>
                <FormItem v-if="showV6" :label="$t('tasks.edit.ipv6Ranges')" :help="$t('tasks.edit.rangesHelp')">
                  <Textarea v-model="form.speedTest.ipv6Ranges" class="text-code min-h-24 font-mono" placeholder="2606:4700::/32" />
                </FormItem>
              </div>
            </section>

            <Collapsible v-model:open="advancedOpen">
              <CollapsibleTrigger as-child>
                <button type="button" class="text-muted-foreground hover:text-foreground flex items-center gap-1 text-xs font-medium transition-colors">
                  <ChevronRight :class="['size-3.5 transition-transform duration-200', advancedOpen && 'rotate-90']" />{{ $t('tasks.edit.advanced') }}
                </button>
              </CollapsibleTrigger>
              <CollapsibleContent class="pt-2">
                <FormItem :label="$t('tasks.edit.extraArgs')" :help="$t('tasks.edit.extraArgsHelp')">
                  <Input v-model="form.speedTest.extraArgs" class="font-mono" :placeholder="$t('tasks.edit.extraArgsPlaceholder')" />
                </FormItem>
              </CollapsibleContent>
            </Collapsible>
          </CardContent>
        </Card>

        <!-- 目标记录 -->
        <Card>
          <CardHeader>
            <CardTitle class="flex items-center gap-2">
              <Globe class="text-muted-foreground size-4" />{{ $t('tasks.targets') }}<ToneBadge>{{ form.targets.length }}</ToneBadge>
            </CardTitle>
            <CardDescription>{{ $t('tasks.edit.targetsDesc') }}</CardDescription>
            <CardAction>
              <Button type="button" variant="outline" size="sm" :disabled="!accounts.length" @click="addTarget"><Plus />{{ $t('common.add') }}</Button>
            </CardAction>
          </CardHeader>
          <CardContent>
            <EmptyState v-if="!accounts.length" compact :icon="UserRoundKey" :title="$t('tasks.edit.noAccount')" :description="$t('tasks.edit.noAccountDesc')">
              <Button type="button" size="sm" @click="router.push('/accounts')">{{ $t('tasks.edit.addAccount') }}</Button>
            </EmptyState>
            <EmptyState v-else-if="!form.targets.length" compact :icon="Globe" :title="$t('tasks.edit.v.targets')">
              <Button type="button" size="sm" variant="outline" @click="addTarget"><Plus />{{ $t('tasks.edit.addTarget') }}</Button>
            </EmptyState>
            <div v-else class="grid grid-cols-1 gap-3 2xl:gap-2">
              <!-- 2xl 以上的单行列标题 -->
              <div class="text-muted-foreground text-label hidden gap-2 px-0.5 font-medium 2xl:grid 2xl:grid-cols-[minmax(0,1.4fr)_minmax(0,1.3fr)_minmax(0,0.85fr)_76px_minmax(0,0.9fr)_32px]">
                <span>{{ $t('tasks.edit.colAccount') }}</span><span>{{ $t('tasks.edit.colDomain') }}</span><span>{{ $t('tasks.edit.colRr') }}</span><span>TTL</span><span>{{ $t('tasks.edit.colLineProxy') }}</span><span />
              </div>
              <div v-for="(t, i) in form.targets" :key="i" class="grid grid-cols-1 gap-1.5 border-b pb-3 last:border-b-0 last:pb-0 2xl:gap-1 2xl:pb-2">
                <div class="grid grid-cols-2 items-end gap-2 sm:grid-cols-6 2xl:grid-cols-[minmax(0,1.4fr)_minmax(0,1.3fr)_minmax(0,0.85fr)_76px_minmax(0,0.9fr)_32px] 2xl:items-center">
                  <div class="col-span-2 min-w-0 sm:col-span-3 2xl:col-span-1">
                    <span class="text-muted-foreground mb-1 block text-xs 2xl:hidden">{{ $t('tasks.edit.colAccount') }}</span>
                    <Select :model-value="t.accountId || undefined" @update:model-value="onAccountChange(t, $event)">
                      <!-- 触发器只显示服务商徽标 + 账号名，避免截断；下拉项仍显示“名称 · 服务商” -->
                      <SelectTrigger class="w-full">
                        <span v-if="accountById(t.accountId)" class="flex min-w-0 items-center gap-2">
                          <BrandIcon
                            kind="provider"
                            :type="accountById(t.accountId)!.provider"
                            :name="meta.providerName(accountById(t.accountId)!.provider)"
                            :title="meta.providerName(accountById(t.accountId)!.provider)"
                            class="size-5 rounded"
                          />
                          <span class="truncate" :title="accountById(t.accountId)!.name">{{ accountById(t.accountId)!.name }}</span>
                        </span>
                        <SelectValue v-else :placeholder="$t('tasks.edit.pickAccount')" />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem v-for="a in accounts" :key="a.id" :value="a.id">
                          <BrandIcon kind="provider" :type="a.provider" :name="meta.providerName(a.provider)" class="size-5 rounded" />
                          {{ a.name }} <span class="text-muted-foreground text-xs">· {{ meta.providerName(a.provider) }}</span>
                        </SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                  <div class="col-span-2 min-w-0 sm:col-span-3 2xl:col-span-1">
                    <span class="text-muted-foreground mb-1 block text-xs 2xl:hidden">{{ $t('tasks.edit.colDomain') }}</span>
                    <SuggestInput
                      v-model="t.domain"
                      :options="domains[t.accountId]?.list ?? []"
                      :loading="domains[t.accountId]?.loading"
                      placeholder="example.com"
                      @open="t.accountId && loadDomains(t.accountId)"
                    />
                  </div>
                  <div class="col-span-1 min-w-0 sm:col-span-2 2xl:col-span-1">
                    <span class="text-muted-foreground mb-1 block text-xs 2xl:hidden">{{ $t('tasks.edit.colRr') }}</span>
                    <Input v-model="t.rr" placeholder="www / @" class="font-mono" :title="$t('tasks.edit.colRr')" />
                  </div>
                  <div class="col-span-1 min-w-0 sm:col-span-1 2xl:col-span-1">
                    <span class="text-muted-foreground mb-1 block text-xs 2xl:hidden">TTL</span>
                    <NumInput v-model="t.ttl" :min="1" :max="86400" :title="isCloudflare(t.accountId) ? $t('tasks.edit.ttlAutoTitle') : 'TTL'" />
                  </div>
                  <div class="col-span-1 min-w-0 sm:col-span-2 2xl:col-span-1">
                    <template v-if="t.accountId && !isCloudflare(t.accountId)">
                      <span class="text-muted-foreground mb-1 block text-xs 2xl:hidden">{{ $t('tasks.edit.colLine') }}</span>
                      <Input v-model="t.line" :placeholder="$t('tasks.edit.defaultLine')" />
                    </template>
                    <label v-else class="flex h-9 cursor-pointer items-center gap-2 text-sm">
                      <Switch v-model="t.proxied" /><span>{{ $t('tasks.edit.proxied') }}</span>
                    </label>
                  </div>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    class="text-muted-foreground hover:text-destructive col-span-1 size-8 justify-self-end sm:col-span-1 2xl:col-span-1"
                    :aria-label="$t('common.delete')"
                    :title="$t('common.delete')"
                    @click="form.targets.splice(i, 1)"
                  >
                    <Trash2 />
                  </Button>
                </div>
                <div class="flex flex-wrap items-center gap-x-3 gap-y-1 px-0.5 text-xs">
                  <span :class="['font-mono break-all', fqdn(t) ? 'text-primary' : 'text-muted-foreground']">{{ fqdn(t) || $t('tasks.edit.noDomain') }}</span>
                  <span v-if="isCloudflare(t.accountId)" class="text-muted-foreground">{{ $t('tasks.edit.ttlAuto') }}</span>
                  <button type="button" class="text-muted-foreground hover:text-foreground inline-flex items-center gap-1" @click="viewRecords(t)">
                    <Search class="size-3" />{{ $t('tasks.edit.viewRecords') }}
                  </button>
                  <span v-if="isCloudflare(t.accountId) && t.proxied" class="text-warning inline-flex items-center gap-1">
                    <TriangleAlert class="size-3.5" />{{ $t('tasks.edit.proxiedWarn') }}
                  </span>
                </div>
              </div>
            </div>
          </CardContent>
        </Card>

        <HealthHistory
          v-if="!isNew"
          :task-id="taskId"
          :enabled="form.healthCheck.enabled"
          :initial-state="healthState"
          :next-run-at="healthNextRunAt"
        />

        <!-- 更新策略 -->
        <Card>
          <CardHeader>
            <CardTitle class="flex items-center gap-2"><SlidersHorizontal class="text-muted-foreground size-4" />{{ $t('tasks.edit.updatePolicy') }}</CardTitle>
          </CardHeader>
          <CardContent class="grid grid-cols-1 gap-3">
            <FormItem :label="$t('tasks.edit.recordCount')" :help="$t('tasks.edit.recordCountHelp')">
              <NumInput v-model="form.update.recordCount" :min="1" :max="10" :suffix="$t('tasks.edit.recordUnit')" class="max-w-40" />
            </FormItem>
            <div class="divide-y rounded-lg border">
              <SettingRow :label="$t('tasks.edit.skipUnchanged')" :description="$t('tasks.edit.skipUnchangedDesc')">
                <Switch v-model="form.update.skipUnchanged" />
              </SettingRow>
            </div>
          </CardContent>
        </Card>

        <!-- 通知 -->
        <Card>
          <CardHeader>
            <CardTitle class="flex items-center gap-2"><Bell class="text-muted-foreground size-4" />{{ $t('tasks.edit.notify') }}</CardTitle>
            <CardDescription>
              {{ $t('tasks.edit.notifyDesc') }} · <router-link to="/notifiers" class="text-primary hover:underline">{{ $t('tasks.edit.manage') }}</router-link>
            </CardDescription>
          </CardHeader>
          <CardContent class="grid grid-cols-1 gap-4">
            <p v-if="!notifiers.length" class="text-muted-foreground text-xs">{{ $t('tasks.edit.noNotifiers') }}</p>
            <div v-else class="divide-y rounded-lg border">
              <label v-for="nt in notifiers" :key="nt.id" class="hover:bg-accent/40 flex cursor-pointer items-center gap-3 px-3 py-2.5">
                <Checkbox :model-value="form.notifierIds.includes(nt.id)" @update:model-value="toggleNotifier(nt.id, !!$event)" />
                <BrandIcon kind="notifier" :type="nt.type" :name="meta.notifierName(nt.type)" class="size-6 shrink-0" />
                <div class="flex min-w-0 flex-1 flex-col gap-0.5 sm:flex-row sm:items-center sm:justify-between sm:gap-3">
                  <span class="min-w-0 truncate text-sm" :title="nt.name">{{ nt.name }}</span>
                  <span class="text-muted-foreground shrink-0 text-xs">
                    {{ notifierSummary(nt) }}
                  </span>
                </div>
              </label>
            </div>

            <template v-if="form.notifierIds.length">
              <FormItem :label="$t('tasks.edit.notifyMode')" :help="form.notify.mode === 'custom' ? $t('tasks.edit.notifyModeCustomHelp') : $t('tasks.edit.notifyModeChannelHelp')">
                <Tabs :model-value="form.notify.mode" @update:model-value="setNotifyMode">
                  <TabsList class="grid h-auto w-full grid-cols-2 sm:inline-flex sm:h-9 sm:w-auto">
                    <TabsTrigger value="channel" class="min-h-7.5 px-2 text-xs whitespace-normal text-center leading-tight sm:px-3 sm:text-sm sm:whitespace-nowrap">{{ $t('tasks.edit.notifyModeChannel') }}</TabsTrigger>
                    <TabsTrigger value="custom" class="min-h-7.5 px-2 text-xs whitespace-normal text-center leading-tight sm:px-3 sm:text-sm sm:whitespace-nowrap">{{ $t('tasks.edit.notifyModeCustom') }}</TabsTrigger>
                  </TabsList>
                </Tabs>
              </FormItem>

              <template v-if="form.notify.mode === 'custom'">
                <FormItem :label="$t('tasks.edit.notifyEvents')" :help="$t('tasks.edit.notifyEventsHelp')">
                  <NotifyEventPicker :model-value="form.notify.events" @update:model-value="setTaskNotifyEvents" />
                </FormItem>

                <FormItem :label="$t('tasks.edit.notifyDedup')" :help="$t('tasks.edit.notifyDedupHelp')">
                  <Tabs :model-value="taskDedupMode" @update:model-value="setTaskDedupMode">
                    <TabsList class="grid h-auto w-full grid-cols-[minmax(0,1.55fr)_minmax(0,1fr)_minmax(0,1fr)] sm:inline-flex sm:h-9 sm:w-auto">
                      <TabsTrigger value="inherit" class="min-h-7.5 px-2 text-xs whitespace-nowrap text-center leading-tight sm:px-3 sm:text-sm">{{ $t('tasks.edit.notifyDedupInherit') }}</TabsTrigger>
                      <TabsTrigger value="on" class="min-h-7.5 px-2 text-xs whitespace-nowrap text-center leading-tight sm:px-3 sm:text-sm">{{ $t('tasks.edit.notifyDedupOn') }}</TabsTrigger>
                      <TabsTrigger value="off" class="min-h-7.5 px-2 text-xs whitespace-nowrap text-center leading-tight sm:px-3 sm:text-sm">{{ $t('tasks.edit.notifyDedupOff') }}</TabsTrigger>
                    </TabsList>
                  </Tabs>
                </FormItem>
              </template>
            </template>
          </CardContent>
        </Card>

        <!-- 吸底保存栏（仅在内容区宽度内） -->
        <div class="bg-background/85 sticky bottom-0 z-10 flex justify-end gap-2 border-t py-3 backdrop-blur">
          <Button type="button" variant="outline" @click="router.push('/tasks')">{{ $t('common.cancel') }}</Button>
          <Button type="submit" :disabled="saving"><Loader2 v-if="saving" class="animate-spin" /><Save v-else />{{ $t('tasks.edit.save') }}</Button>
        </div>
      </form>

      <!-- 右侧摘要（xl 以上） -->
      <aside class="hidden xl:sticky xl:top-18 xl:block">
        <Card>
          <CardHeader>
            <CardTitle class="flex items-center gap-2"><ClipboardList class="text-muted-foreground size-4" />{{ $t('tasks.edit.summary') }}</CardTitle>
          </CardHeader>
          <CardContent class="grid grid-cols-1 gap-3 text-sm">
            <div>
              <div class="text-muted-foreground text-xs">{{ $t('common.status') }}</div>
              <div class="mt-0.5 flex items-center gap-2">
                <ToneBadge :tone="form.enabled ? 'success' : 'neutral'">{{ form.enabled ? $t('common.enabled') : $t('common.disabled') }}</ToneBadge>
                <ToneBadge>{{ ipTypeLabel[form.ipType] }}</ToneBadge>
              </div>
            </div>
            <div>
              <div class="text-muted-foreground text-xs">{{ $t('tasks.schedule') }}</div>
              <div class="mt-0.5">{{ describeCron(form.cron) }}</div>
              <div v-if="form.cron.trim() && nextRuns.length" class="text-muted-foreground text-xs tabular-nums">
                {{ $t('tasks.edit.nextRun', { time: fmtTime(nextRuns[0], 'MM-DD HH:mm'), rel: fromNow(nextRuns[0]) }) }}
              </div>
            </div>
            <div>
              <div class="text-muted-foreground text-xs">{{ $t('tasks.edit.perType') }}</div>
              <div class="mt-0.5 tabular-nums">{{ $t('tasks.edit.topN', { n: form.update.recordCount || 1 }) }}{{ form.update.skipUnchanged ? ` · ${$t('tasks.edit.skipShort')}` : '' }}</div>
            </div>
            <div>
              <div class="text-muted-foreground text-xs">{{ $t('tasks.edit.willWrite', { n: summaryRecords.length }) }}</div>
              <ul v-if="summaryRecords.length" class="mt-1 grid grid-cols-1 gap-1">
                <li v-for="r in summaryRecords" :key="r.key" class="flex min-w-0 items-center gap-1.5">
                  <ToneBadge class="shrink-0 px-1">{{ r.type }}</ToneBadge>
                  <span class="text-code min-w-0 truncate font-mono" :title="r.fqdn">{{ r.fqdn }}</span>
                </li>
              </ul>
              <p v-else class="text-muted-foreground mt-0.5 text-xs">{{ $t('tasks.edit.noTargetsYet') }}</p>
            </div>
            <div>
              <div class="text-muted-foreground text-xs">{{ $t('tasks.edit.notifiers') }}</div>
              <div class="mt-0.5">{{ form.notifierIds.length ? $t('tasks.edit.notifierCount', { n: form.notifierIds.length }) : $t('tasks.edit.noNotify') }}</div>
              <div v-if="form.notifierIds.length" class="text-muted-foreground text-xs">
                {{
                  form.notify.mode === 'custom'
                    ? $t('tasks.edit.notifySummaryCustom', { n: form.notify.events.length })
                    : $t('tasks.edit.notifySummaryChannel')
                }}
              </div>
            </div>
          </CardContent>
        </Card>
      </aside>
    </div>

    <Dialog v-model:open="rec.open">
      <DialogContent class="sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{{ $t('tasks.edit.existingRecords') }}</DialogTitle>
          <DialogDescription class="font-mono break-all">{{ rec.title }}</DialogDescription>
        </DialogHeader>
        <div class="max-h-[60dvh] overflow-y-auto rounded-lg border">
          <div v-if="rec.loading" class="grid grid-cols-1 gap-2 p-4"><Skeleton v-for="i in 3" :key="i" class="h-8" /></div>
          <EmptyState v-else-if="rec.error" :icon="CircleX" compact :title="$t('tasks.edit.queryFailed')" />
          <EmptyState v-else-if="!rec.records.length" :icon="Globe" compact :title="$t('tasks.edit.noRecords')" :description="$t('tasks.edit.noRecordsDesc')" />
          <Table v-else>
            <TableHeader>
              <TableRow>
                <TableHead>{{ $t('tasks.edit.colFqdn') }}</TableHead>
                <TableHead>{{ $t('common.type') }}</TableHead>
                <TableHead>{{ $t('tasks.edit.colValue') }}</TableHead>
                <TableHead class="text-right">TTL</TableHead>
                <TableHead>{{ $t('tasks.edit.colProxyLine') }}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-for="r in rec.records" :key="r.id">
                <TableCell class="min-w-32 font-medium whitespace-normal break-all">{{ r.fqdn }}</TableCell>
                <TableCell><ToneBadge>{{ r.type }}</ToneBadge></TableCell>
                <TableCell class="text-code min-w-32 font-mono whitespace-normal break-all">{{ r.value }}</TableCell>
                <TableCell class="text-right">{{ r.ttl }}</TableCell>
                <TableCell>
                  <ToneBadge v-if="r.proxied" tone="warning">{{ $t('tasks.edit.isProxied') }}</ToneBadge>
                  <span v-else class="text-muted-foreground text-xs">{{ r.line || '-' }}</span>
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </div>
      </DialogContent>
    </Dialog>
  </div>
</template>
