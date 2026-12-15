<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronDown, ChevronRight, CircleX, ExternalLink, Gauge, RefreshCw } from '@lucide/vue'
import { tasksApi } from '@/api'
import type { HealthCheckHistory, HealthCheckStatus, HealthResult, HealthStatus } from '@/api/types'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import CopyText from '@/components/CopyText.vue'
import EmptyState from '@/components/EmptyState.vue'
import ToneBadge from '@/components/ToneBadge.vue'
import { useVisibleInterval } from '@/utils/useMedia'
import { fmtLatency, fmtPercent, fmtTime, fromNow, dayjs } from '@/utils/format'

const props = defineProps<{
  taskId: number
  enabled?: boolean
  initialState?: HealthStatus
  nextRunAt?: string | null
}>()

const INITIAL_VISIBLE = 5
const LOAD_MORE_STEP = 10

const { t } = useI18n()
const loading = ref(false)
const loaded = ref(false)
const failed = ref(false)
const items = ref<HealthCheckHistory[]>([])
const state = ref<HealthStatus | undefined>(props.initialState)
const visibleCount = ref(INITIAL_VISIBLE)

const latest = computed(() => items.value[0])
const effectiveState = computed(() => state.value ?? props.initialState)
const currentStatus = computed(() => effectiveState.value?.lastStatus || effectiveState.value?.status || latest.value?.status || null)
const visibleItems = computed(() => items.value.slice(0, visibleCount.value))
const remainingCount = computed(() => Math.max(0, items.value.length - visibleCount.value))
const canCollapse = computed(() => items.value.length > INITIAL_VISIBLE && visibleCount.value > INITIAL_VISIBLE)

function showMore() {
  visibleCount.value = Math.min(items.value.length, visibleCount.value + LOAD_MORE_STEP)
}

function collapseList() {
  visibleCount.value = INITIAL_VISIBLE
}

watch(
  () => props.taskId,
  () => {
    visibleCount.value = INITIAL_VISIBLE
  },
)

const statusLabel = (status?: HealthCheckStatus | null) => {
  if (status === 'healthy') return t('health.history.statusHealthy')
  if (status === 'unhealthy') return t('health.history.statusUnhealthy')
  if (status === 'unknown') return t('health.history.statusUnknown')
  if (status === 'skipped') return t('health.history.statusSkipped')
  return t('health.history.statusUnknown')
}

const statusTone = (status?: HealthCheckStatus | null) => {
  if (status === 'healthy') return 'success' as const
  if (status === 'unhealthy') return 'danger' as const
  if (status === 'unknown') return 'warning' as const
  if (status === 'skipped') return 'neutral' as const
  return 'neutral' as const
}

function resultStatus(result: HealthResult, item: HealthCheckHistory): HealthCheckStatus {
  if (result.status) return result.status
  if (item.status === 'unknown' || item.status === 'skipped') return item.status
  if (result.reason?.toLowerCase().includes('unknown') || result.reason?.toLowerCase().includes('provider')) return 'unknown'
  return result.healthy ? 'healthy' : 'unhealthy'
}

function reasonLabel(reason?: string) {
  if (!reason) return ''
  const known: Record<string, string> = {
    proxied: 'health.history.reasonProxySkipped',
    proxySkipped: 'health.history.reasonProxySkipped',
    provider: 'health.history.reasonProviderUnavailable',
    providerUnavailable: 'health.history.reasonProviderUnavailable',
    unsupportedLine: 'health.history.reasonUnsupportedLine',
    missingResult: 'health.history.reasonNoResult',
    noResult: 'health.history.reasonNoResult',
    probeError: 'health.history.reasonProbeError',
    invalidIP: 'health.history.reasonInvalidIp',
    proxyDetected: 'health.history.reasonProxyDetected',
    noRecords: 'health.history.reasonNoRecords',
    busy: 'health.history.reasonBusy',
    disabled: 'health.history.reasonDisabled',
    unreachable: 'health.history.reasonUnreachable',
    timeout: 'health.history.reasonTimeout',
    unknown: 'health.history.statusUnknown',
    skipped: 'health.history.statusSkipped',
    latency: 'health.history.reasonThresholdLatency',
    speed: 'health.history.reasonThresholdSpeed',
    loss: 'health.history.reasonLoss',
    verifyFailed: 'health.history.reasonVerifyFailed',
  }
  return known[reason] ? t(known[reason]) : reason
}

function targetLabel(result: HealthResult) {
  if (result.fqdn) return result.accountName ? `${result.fqdn} · ${result.accountName}` : result.fqdn
  if (result.accountName) return result.accountName
  return t('health.history.targetFallback', { key: result.targetKey })
}

function metric(value: number | null | undefined, measured = true, formatter: (v: number) => string) {
  return measured && typeof value === 'number' && Number.isFinite(value) && value > 0 ? formatter(value) : t('health.history.measuredUnavailable')
}

function speedMetric(result: HealthResult) {
  if (result.speedMeasured !== false && typeof result.speed === 'number' && Number.isFinite(result.speed) && result.speed >= 0) {
    return `${result.speed.toFixed(2)} MB/s`
  }
  return t('health.history.measuredUnavailable')
}

function lossMetric(result: HealthResult) {
  return result.lossMeasured !== false && typeof result.lossRate === 'number' && Number.isFinite(result.lossRate)
    ? fmtPercent(result.lossRate)
    : t('health.history.measuredUnavailable')
}

const cooldownActive = computed(() => {
  const until = effectiveState.value?.cooldownUntil
  return !!until && dayjs(until).isAfter(dayjs())
})

async function load() {
  if (!props.taskId) return
  loading.value = true
  failed.value = false
  try {
    const response = await tasksApi.health(props.taskId, 50)
    state.value = response?.state ?? props.initialState
    items.value = response?.items ?? []
    loaded.value = true
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}

onMounted(load)
useVisibleInterval(() => {
  if (!loading.value) load()
}, 30000)

defineExpose({ reload: load })
</script>

<template>
  <Card class="gap-0 overflow-hidden py-0">
    <CardHeader class="border-b py-3.5 [.border-b]:pb-3.5">
      <div class="flex items-center justify-between gap-3">
        <div class="flex min-w-0 flex-wrap items-center gap-2">
          <CardTitle class="flex items-center gap-2">
            <Gauge class="text-muted-foreground size-4 shrink-0" />{{ t('health.history.title') }}
          </CardTitle>
          <ToneBadge v-if="currentStatus" :tone="statusTone(currentStatus)">
            {{ statusLabel(currentStatus) }}
          </ToneBadge>
          <ToneBadge v-if="loaded && items.length" tone="neutral" class="tabular-nums">{{ items.length }}</ToneBadge>
        </div>
        <Button type="button" variant="ghost" size="icon" class="size-8 shrink-0" :aria-label="t('health.history.refresh')" :disabled="loading" @click="load">
          <RefreshCw :class="loading ? 'animate-spin' : ''" />
        </Button>
      </div>
    </CardHeader>
    <CardContent class="grid grid-cols-1 gap-4 p-4 sm:p-5">
      <Alert v-if="!enabled" class="border-muted-foreground/20">
        <AlertDescription>{{ t('health.history.disabled') }}</AlertDescription>
      </Alert>

      <div v-if="effectiveState || latest" class="grid grid-cols-2 gap-3 text-sm sm:grid-cols-4">
        <div class="min-w-0">
          <div class="text-muted-foreground text-xs">{{ t('health.history.latest') }}</div>
          <div class="mt-1 font-medium tabular-nums">{{ fmtTime(effectiveState?.lastCheckedAt || latest?.checkedAt) }}</div>
          <div v-if="effectiveState?.lastCheckedAt || latest?.checkedAt" class="text-muted-foreground text-xs">{{ fromNow(effectiveState?.lastCheckedAt || latest?.checkedAt) }}</div>
        </div>
        <div class="min-w-0">
          <div class="text-muted-foreground text-xs">{{ t('health.history.status') }}</div>
          <div class="mt-1"><ToneBadge :tone="statusTone(effectiveState?.lastStatus || effectiveState?.status || latest?.status)">{{ statusLabel(effectiveState?.lastStatus || effectiveState?.status || latest?.status) }}</ToneBadge></div>
        </div>
        <div class="min-w-0">
          <div class="text-muted-foreground text-xs">{{ t('health.history.consecutive') }}</div>
          <div class="mt-1 font-medium tabular-nums">{{ effectiveState?.consecutiveFailures ?? 0 }}</div>
        </div>
        <div class="min-w-0">
          <div class="text-muted-foreground text-xs">{{ cooldownActive ? t('health.history.cooldown') : t('health.history.next') }}</div>
          <div class="mt-1 font-medium tabular-nums">{{ fmtTime(cooldownActive ? effectiveState?.cooldownUntil : props.nextRunAt) }}</div>
        </div>
      </div>

      <div v-if="loading && !loaded" class="grid grid-cols-1 gap-2">
        <Skeleton v-for="i in 3" :key="i" class="h-12 rounded-md" />
      </div>
      <EmptyState v-else-if="failed" :icon="CircleX" compact :title="t('health.history.loadFailed')" :description="t('health.history.loadFailedDesc')">
        <Button variant="outline" size="sm" @click="load">{{ t('common.retry') }}</Button>
      </EmptyState>
      <EmptyState v-else-if="loaded && !items.length" compact :title="t('health.history.noChecks')" :description="t('health.history.noChecksDesc')" />

      <div v-else class="grid grid-cols-1 gap-3">
        <details
          v-for="item in visibleItems"
          :key="item.id"
          class="group min-w-0 overflow-hidden rounded-lg border transition-colors open:border-border/80"
          :open="item.id === latest?.id"
        >
          <summary class="hover:bg-accent/40 group-open:bg-muted/30 flex cursor-pointer list-none flex-wrap items-center gap-x-2 gap-y-1.5 px-3 py-2.5 transition-colors [&::-webkit-details-marker]:hidden">
            <ChevronRight class="text-muted-foreground size-4 shrink-0 transition-transform duration-150 group-open:rotate-90" />
            <ToneBadge :tone="statusTone(item.status)">{{ statusLabel(item.status) }}</ToneBadge>
            <span class="text-sm font-medium tabular-nums">{{ fmtTime(item.checkedAt) }}</span>
            <span class="text-muted-foreground text-xs">{{ item.results?.length ?? 0 }} IP</span>
            <div
              v-if="item.failureReason || item.triggeredRunId"
              class="flex w-full items-center justify-between gap-2 pl-6 sm:contents"
            >
              <span
                v-if="item.failureReason"
                class="text-muted-foreground min-w-0 flex-1 truncate text-xs"
                :title="reasonLabel(item.failureReason)"
              >
                {{ reasonLabel(item.failureReason) }}
              </span>
              <span v-else class="sm:hidden" />
              <router-link
                v-if="item.triggeredRunId"
                :to="`/runs/${item.triggeredRunId}`"
                class="text-primary inline-flex shrink-0 items-center gap-1 text-xs hover:underline sm:ml-auto"
                @click.stop
              >
                {{ t('health.history.viewRun') }} <ExternalLink class="size-3" />
              </router-link>
            </div>
          </summary>
          <div class="bg-muted/15 min-w-0 border-t">
            <!-- 移动端堆叠卡片：完整展示目标、IPv4/IPv6、指标与报错，无需横向滚动 -->
            <div class="divide-y md:hidden">
              <div v-for="(result, index) in item.results ?? []" :key="`m-${result.ip}-${index}`" class="grid grid-cols-1 gap-2 p-3 text-xs">
                <div class="flex items-start justify-between gap-2">
                  <div class="min-w-0 flex-1 font-medium wrap-anywhere">{{ targetLabel(result) }}</div>
                  <div class="flex shrink-0 items-center gap-1.5">
                    <ToneBadge class="font-mono">{{ result.ipType }}</ToneBadge>
                    <ToneBadge :tone="statusTone(resultStatus(result, item))">{{ statusLabel(resultStatus(result, item)) }}</ToneBadge>
                  </div>
                </div>
                <div class="font-mono">
                  <CopyText v-if="result.ip" :text="result.ip" />
                  <span v-else class="text-muted-foreground">-</span>
                </div>
                <div class="bg-background/70 grid grid-cols-3 gap-2 rounded-md border px-2.5 py-1.5 tabular-nums">
                  <div class="min-w-0">
                    <div class="text-muted-foreground">{{ t('health.history.latency') }}</div>
                    <div class="mt-0.5 font-medium whitespace-nowrap">{{ metric(result.latency, result.latencyMeasured !== false, fmtLatency) }}</div>
                  </div>
                  <div class="min-w-0">
                    <div class="text-muted-foreground">{{ t('health.history.speed') }}</div>
                    <div class="mt-0.5 font-medium whitespace-nowrap">{{ speedMetric(result) }}</div>
                  </div>
                  <div class="min-w-0">
                    <div class="text-muted-foreground">{{ t('health.history.loss') }}</div>
                    <div class="mt-0.5 font-medium whitespace-nowrap">{{ lossMetric(result) }}</div>
                  </div>
                </div>
                <div v-if="result.reason || result.detail" class="text-muted-foreground space-y-0.5 wrap-anywhere">
                  <div v-if="result.reason" class="text-foreground/80">{{ reasonLabel(result.reason) }}</div>
                  <div v-if="result.detail">{{ result.detail }}</div>
                </div>
              </div>
            </div>

            <!-- 桌面端对齐表格：数值列不折行，多条展开时列宽统一 -->
            <div class="hidden md:block">
              <Table class="table-fixed">
                <TableHeader>
                  <TableRow class="bg-muted/25 hover:bg-muted/25">
                    <TableHead class="w-[22%] pl-3">{{ t('health.history.target') }}</TableHead>
                    <TableHead class="w-11 px-1.5">{{ t('health.history.ipType') }}</TableHead>
                    <TableHead class="w-[21%] px-1.5">IP</TableHead>
                    <TableHead class="w-24 px-1.5 text-right">{{ t('health.history.latency') }}</TableHead>
                    <TableHead class="w-24 px-1.5 text-right">{{ t('health.history.speed') }}</TableHead>
                    <TableHead class="hidden w-20 px-1.5 text-right 2xl:table-cell">{{ t('health.history.loss') }}</TableHead>
                    <TableHead class="pr-3">{{ t('health.history.reason') }}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  <TableRow v-for="(result, index) in item.results ?? []" :key="`${result.ip}-${index}`">
                    <TableCell class="whitespace-normal wrap-anywhere pl-3 text-xs font-medium">{{ targetLabel(result) }}</TableCell>
                    <TableCell class="px-1.5 font-mono text-xs">{{ result.ipType }}</TableCell>
                    <TableCell class="px-1.5 font-mono text-xs whitespace-normal break-all">
                      <CopyText v-if="result.ip" :text="result.ip" />
                      <span v-else>-</span>
                    </TableCell>
                    <TableCell class="px-1.5 text-right text-xs tabular-nums whitespace-nowrap">
                      <div>{{ metric(result.latency, result.latencyMeasured !== false, fmtLatency) }}</div>
                      <div
                        v-if="result.lossMeasured !== false && typeof result.lossRate === 'number' && Number.isFinite(result.lossRate)"
                        class="text-muted-foreground mt-0.5 2xl:hidden"
                      >
                        {{ t('health.history.loss') }} {{ fmtPercent(result.lossRate) }}
                      </div>
                    </TableCell>
                    <TableCell class="px-1.5 text-right text-xs tabular-nums whitespace-nowrap">{{ speedMetric(result) }}</TableCell>
                    <TableCell class="hidden px-1.5 text-right text-xs tabular-nums whitespace-nowrap 2xl:table-cell">{{ lossMetric(result) }}</TableCell>
                    <TableCell class="pr-3 text-xs whitespace-normal wrap-anywhere">
                      <ToneBadge :tone="statusTone(resultStatus(result, item))">{{ statusLabel(resultStatus(result, item)) }}</ToneBadge>
                      <span v-if="result.reason" class="text-muted-foreground mt-1 block">{{ reasonLabel(result.reason) }}</span>
                      <span v-if="result.detail" class="text-muted-foreground mt-1 block wrap-anywhere">{{ result.detail }}</span>
                    </TableCell>
                  </TableRow>
                </TableBody>
              </Table>
            </div>
            <div v-if="item.triggeredRunId" class="flex flex-wrap items-center gap-2 border-t px-3 py-2 text-xs">
              <span class="text-muted-foreground">{{ t('health.history.triggeredRun') }}:</span>
              <router-link :to="`/runs/${item.triggeredRunId}`" class="text-primary font-mono hover:underline">#{{ item.triggeredRunId }}</router-link>
            </div>
          </div>
        </details>

        <div v-if="items.length > INITIAL_VISIBLE" class="flex flex-wrap items-center justify-between gap-2 pt-1">
          <span class="text-muted-foreground text-xs tabular-nums">
            {{ t('health.history.showingCount', { shown: visibleItems.length, total: items.length }) }}
          </span>
          <div class="flex flex-wrap items-center gap-2">
            <Button v-if="canCollapse" type="button" variant="ghost" size="sm" @click="collapseList">
              {{ t('common.collapse') }}
            </Button>
            <Button v-if="remainingCount > 0" type="button" variant="outline" size="sm" @click="showMore">
              <ChevronDown />{{ t('health.history.showMore', { n: remainingCount }) }}
            </Button>
          </div>
        </div>
      </div>
    </CardContent>
  </Card>
</template>
