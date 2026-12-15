<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  Activity,
  ArrowRight,
  Bell,
  CalendarClock,
  Clock,
  CloudDownload,
  Globe,
  History,
  ListChecks,
  RefreshCw,
  TrendingUp,
  TriangleAlert,
  UserRoundKey,
} from '@lucide/vue'
import { dashboardApi } from '@/api'
import type { Dashboard, RunSummary } from '@/api/types'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import CopyText from '@/components/CopyText.vue'
import EmptyState from '@/components/EmptyState.vue'
import PageHeader from '@/components/PageHeader.vue'
import OnboardingChecklist from '@/components/onboarding/OnboardingChecklist.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import ToneBadge from '@/components/ToneBadge.vue'
import { fmtDuration, fmtLatency, fmtSpeed, fmtTime, fromNow, runTriggerLabel } from '@/utils/format'
import { useVisibleInterval } from '@/utils/useMedia'

const TrendChart = defineAsyncComponent(() => import('@/components/TrendChart.vue'))

const router = useRouter()
const { t } = useI18n()
const data = ref<Dashboard | null>(null)
const loading = ref(false)
const lastUpdated = ref<string>('')
const metric = ref<'latency' | 'speed'>('latency')

async function load(silent = false) {
  if (!silent) loading.value = true
  try {
    data.value = await dashboardApi.get(silent)
    lastUpdated.value = new Date().toISOString()
  } catch {
    /* 已提示 */
  } finally {
    if (!silent) loading.value = false
  }
}

onMounted(() => load())
useVisibleInterval(() => load(true), 10000)

const stats = computed(() => data.value?.stats)
const cfst = computed(() => data.value?.cfst)
const successRate = computed(() => {
  const s = stats.value
  if (!s || !s.runs24h) return null
  return Math.round((s.success24h / s.runs24h) * 100)
})
const enabledNotifierCount = computed(() => stats.value?.enabledNotifierCount ?? stats.value?.notifierCount ?? 0)

function openRun(r: RunSummary) {
  router.push(`/runs/${r.id}`)
}

function onMetric(v: unknown) {
  metric.value = v === 'speed' ? 'speed' : 'latency'
}
</script>

<template>
  <div class="flex flex-col gap-3">
    <PageHeader :title="t('nav.dashboard')" :description="t('dashboard.description')">
      <div class="bg-card inline-flex h-8 items-center overflow-hidden rounded-md border text-xs">
        <Tooltip>
          <TooltipTrigger as-child>
            <span tabindex="0" class="flex h-full cursor-default items-center gap-1.5 px-2.5 select-none focus:outline-none">
              <span class="relative flex size-2">
                <span class="bg-success absolute inline-flex size-full animate-ping rounded-full opacity-75" />
                <span class="bg-success relative inline-flex size-2 rounded-full" />
              </span>
              <span class="text-muted-foreground font-mono tabular-nums">
                {{ lastUpdated ? fmtTime(lastUpdated, 'HH:mm:ss') : '--:--:--' }}
              </span>
            </span>
          </TooltipTrigger>
          <TooltipContent>{{ t('dashboard.autoRefreshTip') }}</TooltipContent>
        </Tooltip>
        <div class="bg-border h-4 w-px" />
        <Tooltip>
          <TooltipTrigger as-child>
            <button
              type="button"
              class="text-muted-foreground hover:text-foreground hover:bg-accent/60 flex h-full w-8 items-center justify-center transition-colors disabled:opacity-50"
              :aria-label="t('common.refresh')"
              :disabled="loading"
              @click="load()"
            >
              <RefreshCw :class="['size-3.5', loading && 'animate-spin']" />
            </button>
          </TooltipTrigger>
          <TooltipContent>{{ t('common.refresh') }}</TooltipContent>
        </Tooltip>
      </div>
    </PageHeader>

    <OnboardingChecklist />

    <Alert v-if="cfst && !cfst.installed" variant="destructive" class="border-destructive/40 bg-destructive/5">
      <TriangleAlert />
      <AlertTitle>{{ t('dashboard.cfstMissing.title') }}</AlertTitle>
      <AlertDescription>
        <p>{{ t('dashboard.cfstMissing.text') }}</p>
        <Button size="sm" variant="destructive" class="mt-2" @click="router.push('/cfst')">{{ t('dashboard.cfstMissing.action') }}<ArrowRight /></Button>
      </AlertDescription>
    </Alert>

    <!-- 紧凑 KPI 统计条 -->
    <div v-if="!data" class="grid grid-cols-2 gap-3 lg:grid-cols-3 xl:grid-cols-5">
      <Skeleton v-for="i in 5" :key="i" :class="['h-[74px] rounded-xl', i === 5 && 'col-span-2 lg:col-span-2 xl:col-span-1']" />
    </div>
    <div v-else-if="stats" class="grid grid-cols-2 gap-3 lg:grid-cols-3 xl:grid-cols-5">
      <Card class="hover:border-primary/40 cursor-pointer flex-row items-center gap-3 px-3.5 py-3 transition-colors" @click="router.push('/tasks')">
        <div class="bg-primary/10 text-primary flex size-9 shrink-0 items-center justify-center rounded-lg">
          <ListChecks class="size-4" />
        </div>
        <div class="min-w-0 flex-1">
          <div class="text-muted-foreground truncate text-xs">{{ t('dashboard.stats.tasks') }}</div>
          <div class="text-lg leading-tight font-semibold tracking-tight tabular-nums">{{ stats.taskCount }}</div>
          <div class="text-muted-foreground mt-0.5 truncate text-[11px] leading-tight">{{ t('dashboard.stats.enabledTasks', { n: stats.enabledTaskCount }) }}</div>
        </div>
      </Card>

      <Card class="hover:border-primary/40 cursor-pointer flex-row items-center gap-3 px-3.5 py-3 transition-colors" @click="router.push('/runs')">
        <div class="bg-info/10 text-info flex size-9 shrink-0 items-center justify-center rounded-lg">
          <Activity class="size-4" />
        </div>
        <div class="min-w-0 flex-1">
          <div class="text-muted-foreground truncate text-xs">{{ t('dashboard.stats.runs24h') }}</div>
          <div class="flex items-baseline gap-1 text-lg leading-tight font-semibold tracking-tight tabular-nums">
            <span class="text-success">{{ stats.success24h }}</span>
            <span class="text-muted-foreground text-sm font-normal">/</span>
            <span :class="stats.failed24h ? 'text-destructive' : ''">{{ stats.failed24h }}</span>
          </div>
          <div class="text-muted-foreground mt-0.5 truncate text-[11px] leading-tight">
            {{ t('dashboard.stats.totalRuns', { n: stats.runs24h }) }}<template v-if="successRate !== null">{{ t('dashboard.stats.successRate', { n: successRate }) }}</template>
          </div>
        </div>
      </Card>

      <Card class="hover:border-primary/40 cursor-pointer flex-row items-center gap-3 px-3.5 py-3 transition-colors" @click="router.push('/accounts')">
        <div class="bg-primary/10 text-primary flex size-9 shrink-0 items-center justify-center rounded-lg">
          <UserRoundKey class="size-4" />
        </div>
        <div class="min-w-0 flex-1">
          <div class="text-muted-foreground truncate text-xs">{{ t('dashboard.stats.accounts') }}</div>
          <div class="text-lg leading-tight font-semibold tracking-tight tabular-nums">{{ stats.accountCount }}</div>
          <div class="text-muted-foreground mt-0.5 truncate text-[11px] leading-tight">{{ t('dashboard.stats.managedRecords', { n: data.records?.length ?? 0 }) }}</div>
        </div>
      </Card>

      <Card class="hover:border-primary/40 cursor-pointer flex-row items-center gap-3 px-3.5 py-3 transition-colors" @click="router.push('/notifiers')">
        <div class="bg-warning/10 text-warning flex size-9 shrink-0 items-center justify-center rounded-lg">
          <Bell class="size-4" />
        </div>
        <div class="min-w-0 flex-1">
          <div class="text-muted-foreground truncate text-xs">{{ t('dashboard.stats.notifiers') }}</div>
          <div class="text-lg leading-tight font-semibold tracking-tight tabular-nums">{{ stats.notifierCount }}</div>
          <div class="text-muted-foreground mt-0.5 truncate text-[11px] leading-tight">{{ t('dashboard.stats.enabledNotifiers', { n: enabledNotifierCount }) }}</div>
        </div>
      </Card>

      <Card
        :class="[
          'col-span-2 cursor-pointer flex-row items-center gap-3 px-3.5 py-3 transition-colors lg:col-span-2 xl:col-span-1',
          cfst?.installed ? 'hover:border-primary/40' : 'border-destructive/50 bg-destructive/5',
        ]"
        @click="router.push('/cfst')"
      >
        <div
          :class="[
            'flex size-9 shrink-0 items-center justify-center rounded-lg',
            cfst?.installed ? 'bg-success/10 text-success' : 'bg-destructive/10 text-destructive',
          ]"
        >
          <CloudDownload class="size-4" />
        </div>
        <div class="min-w-0 flex-1">
          <div class="text-muted-foreground truncate text-xs">{{ t('dashboard.stats.cfstVersion') }}</div>
          <div
            :class="[
              'truncate text-lg leading-tight font-semibold tracking-tight',
              cfst?.installed ? 'tabular-nums' : 'text-destructive',
            ]"
            :title="cfst?.installed ? cfst.version || t('dashboard.stats.installed') : t('dashboard.stats.notInstalled')"
          >
            {{ cfst?.installed ? cfst.version || t('dashboard.stats.installed') : t('dashboard.stats.notInstalled') }}
          </div>
          <div class="text-muted-foreground mt-0.5 truncate text-[11px] leading-tight">CloudflareSpeedTest</div>
        </div>
      </Card>
    </div>

    <template v-if="data">
      <!-- 运行中 -->
      <Card v-if="data.active?.length" class="border-info/30 gap-2.5 py-3">
        <CardHeader class="py-0">
          <CardTitle class="flex items-center gap-2">
            <span class="relative flex size-2">
              <span class="bg-info absolute inline-flex size-full animate-ping rounded-full opacity-75" />
              <span class="bg-info relative inline-flex size-2 rounded-full" />
            </span>
            {{ t('dashboard.active.title') }}
            <ToneBadge tone="info" class="tabular-nums">{{ data.active.length }}</ToneBadge>
          </CardTitle>
        </CardHeader>
        <CardContent class="grid grid-cols-1 gap-2">
          <button
            v-for="r in data.active"
            :key="r.id"
            type="button"
            class="hover:bg-accent/60 group grid grid-cols-1 gap-2 rounded-lg border p-2.5 text-left transition-colors"
            @click="openRun(r)"
          >
            <div class="flex flex-wrap items-center gap-2">
              <StatusBadge :status="r.status" />
              <span class="min-w-0 font-medium break-words">{{ r.taskName }}</span>
              <span class="text-muted-foreground text-xs">
                {{ runTriggerLabel[r.trigger] ?? r.trigger }} · {{ r.startedAt ? t('dashboard.active.startedAt', { time: fromNow(r.startedAt) }) : t('dashboard.active.queuedAt', { time: fromNow(r.createdAt) }) }}
              </span>
              <span class="text-primary ml-auto flex items-center gap-1 text-xs font-medium">
                {{ t('dashboard.active.liveLog') }}<ArrowRight class="size-3.5 transition-transform group-hover:translate-x-0.5" />
              </span>
            </div>
            <div class="bg-muted relative h-1 overflow-hidden rounded-full">
              <div v-if="r.status === 'running'" class="bg-info absolute inset-y-0 w-1/3 animate-[indeterminate_1.4s_ease-in-out_infinite] rounded-full" />
            </div>
          </button>
        </CardContent>
      </Card>

      <div class="grid grid-cols-1 gap-3 xl:grid-cols-3">
        <!-- 当前记录 -->
        <Card class="gap-0 py-0 xl:col-span-2">
          <CardHeader class="border-b py-2.5 [.border-b]:pb-2.5">
            <CardTitle class="flex items-center gap-2">
              <Globe class="text-primary size-4 shrink-0" />
              <span>{{ t('dashboard.records.title') }}</span>
              <ToneBadge tone="neutral" class="tabular-nums">{{ data.records?.length ?? 0 }}</ToneBadge>
            </CardTitle>
            <CardAction class="hidden self-center sm:block">
              <span class="text-muted-foreground text-xs">{{ t('dashboard.records.description') }}</span>
            </CardAction>
          </CardHeader>
          <CardContent class="p-0">
            <EmptyState v-if="!data.records?.length" :icon="Globe" compact :title="t('dashboard.records.emptyTitle')" :description="t('dashboard.records.emptyDesc')">
              <Button v-if="!stats?.taskCount" size="sm" variant="outline" @click="router.push('/welcome')">{{ t('dashboard.quickStart') }}</Button>
              <Button v-else size="sm" variant="outline" @click="router.push('/tasks')">{{ t('dashboard.goRun') }}</Button>
            </EmptyState>
            <template v-else>
              <!-- 移动端紧凑列表：IPv4 不折行、IPv6 完整可读 -->
              <div class="max-h-72 divide-y overflow-y-auto sm:hidden">
                <div v-for="(r, i) in data.records" :key="`mr-${i}`" class="grid grid-cols-1 gap-1 px-4 py-2.5 text-xs">
                  <div class="flex items-start justify-between gap-2">
                    <span class="min-w-0 flex-1 text-sm font-medium break-all">{{ r.fqdn }}</span>
                    <ToneBadge class="shrink-0">{{ r.type }}</ToneBadge>
                  </div>
                  <div class="font-mono"><CopyText :text="r.value" /></div>
                  <div class="text-muted-foreground flex items-center justify-between gap-2">
                    <span class="min-w-0 truncate" :title="r.taskName">{{ r.taskName }}</span>
                    <span class="shrink-0 tabular-nums" :title="fmtTime(r.updatedAt)">{{ fromNow(r.updatedAt) }}</span>
                  </div>
                </div>
              </div>
              <div class="hidden max-h-72 overflow-y-auto sm:block">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead class="pl-5">{{ t('dashboard.records.domain') }}</TableHead>
                      <TableHead class="w-16">{{ t('dashboard.records.type') }}</TableHead>
                      <TableHead class="pr-4 md:pr-2">{{ t('dashboard.records.value') }}</TableHead>
                      <TableHead class="hidden pr-5 md:table-cell lg:pr-2">{{ t('dashboard.records.updated') }}</TableHead>
                      <TableHead class="hidden pr-5 lg:table-cell">{{ t('dashboard.records.task') }}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    <TableRow v-for="(r, i) in data.records" :key="i">
                      <TableCell class="min-w-36 pl-5 font-medium whitespace-normal break-all">
                        <div>{{ r.fqdn }}</div>
                        <div class="text-muted-foreground mt-0.5 line-clamp-1 text-xs wrap-anywhere lg:hidden" :title="r.taskName">
                          {{ r.taskName }}<span class="md:hidden"> · {{ fromNow(r.updatedAt) }}</span>
                        </div>
                      </TableCell>
                      <TableCell><ToneBadge>{{ r.type }}</ToneBadge></TableCell>
                      <TableCell class="min-w-32 pr-4 whitespace-normal md:pr-2"><CopyText :text="r.value" /></TableCell>
                      <TableCell class="text-muted-foreground hidden pr-5 text-xs whitespace-nowrap md:table-cell lg:pr-2" :title="fmtTime(r.updatedAt)">{{ fromNow(r.updatedAt) }}</TableCell>
                      <TableCell class="text-muted-foreground hidden max-w-32 truncate pr-5 text-xs lg:table-cell" :title="r.taskName">{{ r.taskName }}</TableCell>
                    </TableRow>
                  </TableBody>
                </Table>
              </div>
            </template>
          </CardContent>
        </Card>

        <!-- 即将执行 -->
        <Card class="gap-0 py-0">
          <CardHeader class="border-b py-2.5 [.border-b]:pb-2.5">
            <CardTitle class="flex items-center gap-2">
              <CalendarClock class="text-primary size-4 shrink-0" />
              <span>{{ t('dashboard.upcoming.title') }}</span>
              <ToneBadge tone="neutral" class="tabular-nums">{{ data.upcoming?.length ?? 0 }}</ToneBadge>
            </CardTitle>
          </CardHeader>
          <CardContent class="p-0">
            <EmptyState v-if="!data.upcoming?.length" :icon="CalendarClock" compact :title="t('dashboard.upcoming.emptyTitle')" :description="t('dashboard.upcoming.emptyDesc')">
              <Button v-if="!stats?.taskCount" size="sm" variant="outline" @click="router.push('/tasks/new')">{{ t('dashboard.newTask') }}</Button>
              <Button v-else size="sm" variant="outline" @click="router.push('/tasks')">{{ t('dashboard.upcoming.manageTasks') }}</Button>
            </EmptyState>
            <ul v-else class="max-h-72 divide-y overflow-y-auto">
              <li v-for="u in data.upcoming" :key="u.taskId + u.nextRunAt">
                <router-link :to="`/tasks/${u.taskId}`" class="hover:bg-accent/50 flex items-center gap-2.5 px-4 py-2.5 transition-colors sm:px-5">
                  <Clock class="text-muted-foreground size-3.5 shrink-0" />
                  <span class="min-w-0 flex-1 truncate text-sm font-medium" :title="u.taskName">{{ u.taskName }}</span>
                  <span class="text-muted-foreground shrink-0 text-xs tabular-nums" :title="fmtTime(u.nextRunAt)">{{ fromNow(u.nextRunAt) }}</span>
                </router-link>
              </li>
            </ul>
          </CardContent>
        </Card>
      </div>

      <!-- 趋势 -->
      <Card class="gap-2.5 py-3.5">
        <CardHeader class="py-0">
          <CardTitle class="flex items-center gap-2">
            <TrendingUp class="text-primary size-4 shrink-0" />
            <span>{{ t('dashboard.trend.title') }}</span>
            <span class="text-muted-foreground hidden text-xs font-normal sm:inline">{{ t('dashboard.trend.description') }}</span>
          </CardTitle>
          <CardAction class="self-center">
            <Tabs :model-value="metric" @update:model-value="onMetric">
              <TabsList class="h-7">
                <TabsTrigger value="latency" class="px-2.5 text-xs">{{ t('dashboard.trend.latency') }}</TabsTrigger>
                <TabsTrigger value="speed" class="px-2.5 text-xs">{{ t('dashboard.trend.speed') }}</TabsTrigger>
              </TabsList>
            </Tabs>
          </CardAction>
        </CardHeader>
        <CardContent>
          <EmptyState v-if="!data.trend?.length" :icon="TrendingUp" compact :title="t('dashboard.trend.emptyTitle')" :description="t('dashboard.trend.emptyDesc')">
            <Button size="sm" variant="outline" @click="router.push(stats?.taskCount ? '/tasks' : '/welcome')">{{ stats?.taskCount ? t('dashboard.goRun') : t('dashboard.quickStart') }}</Button>
          </EmptyState>
          <TrendChart v-else :data="data.trend" :metric="metric" />
        </CardContent>
      </Card>

      <!-- 最近执行 -->
      <Card class="gap-0 py-0">
        <CardHeader class="border-b py-2.5 [.border-b]:pb-2.5">
          <CardTitle class="flex items-center gap-2">
            <History class="text-primary size-4 shrink-0" />
            <span>{{ t('dashboard.recent.title') }}</span>
            <ToneBadge v-if="data.lastRuns?.length" tone="neutral" class="tabular-nums">{{ data.lastRuns.length }}</ToneBadge>
          </CardTitle>
          <CardAction class="self-center">
            <Button variant="ghost" size="sm" class="h-7 px-2 text-xs" @click="router.push('/runs')">{{ t('common.viewAll') }}<ArrowRight /></Button>
          </CardAction>
        </CardHeader>
        <CardContent class="p-0">
          <EmptyState v-if="!data.lastRuns?.length" :icon="History" compact :title="t('dashboard.recent.emptyTitle')">
            <Button v-if="!stats?.taskCount" size="sm" variant="outline" @click="router.push('/welcome')">{{ t('dashboard.quickStart') }}</Button>
            <Button v-else size="sm" variant="outline" @click="router.push('/tasks')">{{ t('dashboard.goRun') }}</Button>
          </EmptyState>
          <template v-else>
            <!-- 移动端紧凑列表：IPv6 不硬截断，延迟/速度完整可见 -->
            <div class="divide-y md:hidden">
              <button
                v-for="r in data.lastRuns"
                :key="`ml-${r.id}`"
                type="button"
                class="hover:bg-accent/40 grid w-full grid-cols-1 gap-1 px-4 py-2.5 text-left transition-colors"
                @click="openRun(r)"
              >
                <div class="flex items-center justify-between gap-2">
                  <div class="flex min-w-0 items-center gap-1.5">
                    <StatusBadge :status="r.status" />
                    <span class="text-muted-foreground truncate text-xs">{{ runTriggerLabel[r.trigger] ?? r.trigger }}</span>
                  </div>
                  <span class="text-muted-foreground shrink-0 text-xs tabular-nums" :title="fmtTime(r.startedAt || r.createdAt)">
                    {{ fromNow(r.startedAt || r.createdAt) }}
                  </span>
                </div>
                <div class="line-clamp-2 text-sm font-medium wrap-anywhere" :title="r.taskName">{{ r.taskName }}</div>
                <div class="flex items-start justify-between gap-3 text-xs">
                  <div class="min-w-0 flex-1 font-mono text-code break-all">
                    <div v-if="r.bestIPv4" class="whitespace-nowrap">{{ r.bestIPv4 }}</div>
                    <div v-if="r.bestIPv6">{{ r.bestIPv6 }}</div>
                    <span v-if="!r.bestIPv4 && !r.bestIPv6" class="text-muted-foreground">-</span>
                  </div>
                  <div class="shrink-0 text-right tabular-nums whitespace-nowrap">
                    <div>{{ fmtLatency(r.bestLatency) }}</div>
                    <div class="text-muted-foreground">{{ fmtSpeed(r.bestSpeed) }}</div>
                  </div>
                </div>
              </button>
            </div>
            <div class="hidden md:block">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead class="pl-5">{{ t('dashboard.recent.status') }}</TableHead>
                    <TableHead>{{ t('dashboard.recent.task') }}</TableHead>
                    <TableHead>{{ t('dashboard.recent.bestIp') }}</TableHead>
                    <TableHead class="text-right">{{ t('dashboard.recent.latencySpeed') }}</TableHead>
                    <TableHead class="hidden text-right lg:table-cell">{{ t('dashboard.recent.duration') }}</TableHead>
                    <TableHead class="pr-5 text-right">{{ t('dashboard.recent.time') }}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  <TableRow v-for="r in data.lastRuns" :key="r.id" class="cursor-pointer" @click="openRun(r)">
                    <TableCell class="pl-5"><StatusBadge :status="r.status" /></TableCell>
                    <TableCell class="min-w-32 whitespace-normal wrap-anywhere">
                      <div class="line-clamp-2 font-medium" :title="r.taskName">{{ r.taskName }}</div>
                      <div class="text-muted-foreground text-xs">{{ runTriggerLabel[r.trigger] ?? r.trigger }}</div>
                    </TableCell>
                    <TableCell class="text-code min-w-32 font-mono whitespace-normal break-all">
                      <div v-if="r.bestIPv4" class="whitespace-nowrap">{{ r.bestIPv4 }}</div>
                      <div v-if="r.bestIPv6">{{ r.bestIPv6 }}</div>
                      <span v-if="!r.bestIPv4 && !r.bestIPv6" class="text-muted-foreground">-</span>
                    </TableCell>
                    <TableCell class="text-right text-xs tabular-nums whitespace-nowrap">
                      <div>{{ fmtLatency(r.bestLatency) }}</div>
                      <div class="text-muted-foreground">{{ fmtSpeed(r.bestSpeed) }}</div>
                    </TableCell>
                    <TableCell class="text-muted-foreground hidden text-right text-xs tabular-nums whitespace-nowrap lg:table-cell">{{ fmtDuration(r.durationMs) }}</TableCell>
                    <TableCell class="text-muted-foreground pr-5 text-right text-xs whitespace-nowrap" :title="fmtTime(r.startedAt || r.createdAt)">
                      {{ fromNow(r.startedAt || r.createdAt) }}
                    </TableCell>
                  </TableRow>
                </TableBody>
              </Table>
            </div>
          </template>
        </CardContent>
      </Card>
    </template>
  </div>
</template>
