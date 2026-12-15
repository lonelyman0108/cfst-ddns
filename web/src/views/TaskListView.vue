<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { toast } from 'vue-sonner'
import { Copy, EllipsisVertical, FlaskConical, ListChecks, Pencil, Play, Plus, RefreshCw, Trash2 } from '@lucide/vue'
import { errorStatus, runsApi, tasksApi } from '@/api'
import type { Task } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import EmptyState from '@/components/EmptyState.vue'
import PageHeader from '@/components/PageHeader.vue'
import RunSheet from '@/components/RunSheet.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import ToneBadge from '@/components/ToneBadge.vue'
import { confirm } from '@/composables/useConfirm'
import { describeCron } from '@/utils/cron'
import { fmtTime, fromNow, ipTypeLabel, dayjs } from '@/utils/format'
import { useVisibleInterval } from '@/utils/useMedia'

const { t } = useI18n()
const router = useRouter()
const tasks = ref<Task[]>([])
const loaded = ref(false)
const loading = ref(false)
const toggling = ref<Record<number, boolean>>({})
const running = ref<Record<number, boolean>>({})

const sheetOpen = ref(false)
const sheetRunId = ref<number | null>(null)

async function load(silent = false) {
  if (!silent) loading.value = true
  try {
    tasks.value = (await tasksApi.list()) ?? []
    loaded.value = true
  } catch {
    /* 已提示 */
  } finally {
    loading.value = false
  }
}

onMounted(() => load())
useVisibleInterval(() => {
  if (!sheetOpen.value) load(true)
}, 15000)

async function toggle(task: Task, v: boolean) {
  toggling.value[task.id] = true
  try {
    Object.assign(task, await tasksApi.setEnabled(task.id, v))
    toast.success(t(v ? 'tasks.list.enabledToast' : 'tasks.list.disabledToast', { name: task.name }))
  } catch {
    /* 已提示 */
  } finally {
    toggling.value[task.id] = false
  }
}

function openRun(runId: number) {
  sheetRunId.value = runId
  sheetOpen.value = true
}

function healthState(task: Task): 'healthy' | 'unhealthy' | 'unknown' | 'skipped' {
  const s = task.healthStatus?.lastStatus || task.healthStatus?.status
  if (s) return s
  if (task.healthStatus?.lastHealthy === true) return 'healthy'
  if (task.healthStatus?.lastHealthy === false) return 'unhealthy'
  return 'unknown'
}

function healthTone(task: Task) {
  const s = healthState(task)
  return s === 'healthy' ? 'success' : s === 'unhealthy' ? 'danger' : s === 'unknown' ? 'warning' : 'neutral'
}

function healthLabel(task: Task) {
  return t(`health.history.status${healthState(task)[0].toUpperCase()}${healthState(task).slice(1)}`)
}

function cooldownActive(task: Task) {
  const until = task.healthStatus?.cooldownUntil
  return !!until && dayjs(until).isAfter(dayjs())
}


async function runNow(task: Task, dryRun = false) {
  running.value[task.id] = true
  try {
    const { runId } = await tasksApi.run(task.id, { dryRun })
    toast.success(t('tasks.list.queued', { name: task.name }), dryRun ? { description: t('tasks.list.dryRunToast') } : undefined)
    openRun(runId)
    load(true)
  } catch (e) {
    // 409：已在运行或排队，打开正在进行的执行
    if (errorStatus(e) === 409) {
      const active = await runsApi.active().catch(() => [])
      const r = active.find((a) => a.taskId === task.id)
      if (r) openRun(r.id)
    }
  } finally {
    running.value[task.id] = false
  }
}

async function clone(task: Task) {
  try {
    const c = await tasksApi.clone(task.id)
    toast.success(t('tasks.list.cloned', { name: c.name }))
    router.push(`/tasks/${c.id}`)
  } catch {
    /* 已提示 */
  }
}

async function remove(task: Task) {
  const ok = await confirm({
    title: t('tasks.list.deleteTitle', { name: task.name }),
    description: t('tasks.list.deleteDesc'),
    confirmText: t('common.delete'),
    destructive: true,
  })
  if (!ok) return
  try {
    await tasksApi.remove(task.id)
    toast.success(t('tasks.list.deleted'))
    load(true)
  } catch {
    /* 已提示 */
  }
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <PageHeader :title="$t('tasks.list.title')" :description="$t('tasks.list.desc')">
      <Button variant="outline" size="sm" :disabled="loading" @click="load()">
        <RefreshCw :class="loading ? 'animate-spin' : ''" />{{ $t('common.refresh') }}
      </Button>
      <Button size="sm" @click="router.push('/tasks/new')"><Plus />{{ $t('tasks.newTask') }}</Button>
    </PageHeader>

    <Card class="gap-0 overflow-hidden py-0">
      <div v-if="!loaded" class="grid grid-cols-1 gap-3 p-5">
        <Skeleton v-for="i in 4" :key="i" class="h-10" />
      </div>
      <EmptyState v-else-if="!tasks.length" :icon="ListChecks" :title="$t('tasks.list.emptyTitle')" :description="$t('tasks.list.emptyDesc')">
        <Button size="sm" @click="router.push('/tasks/new')"><Plus />{{ $t('tasks.newTask') }}</Button>
        <Button size="sm" variant="outline" @click="router.push({ path: '/welcome', query: { step: 'task' } })">{{ $t('tasks.list.fromTemplate') }}</Button>
      </EmptyState>
      <template v-else>
        <!-- 移动端卡片列表：确保开关与运行/更多操作始终完整可见 -->
        <div class="divide-y md:hidden">
          <div v-for="t in tasks" :key="`m-${t.id}`" class="grid grid-cols-1 gap-2.5 p-4">
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0 flex-1">
                <div class="flex flex-wrap items-center gap-1.5">
                  <router-link :to="`/tasks/${t.id}`" class="font-medium wrap-anywhere hover:underline" :title="t.name">{{ t.name }}</router-link>
                  <StatusBadge v-if="t.running" status="running" />
                </div>
                <div class="text-muted-foreground mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs">
                  <ToneBadge>{{ ipTypeLabel[t.ipType] ?? t.ipType }}</ToneBadge>
                  <span>
                    {{ t.cron ? describeCron(t.cron) : $t('cron.presets.manual')
                    }}<template v-if="t.nextRunAt && t.enabled"> · <span :title="fmtTime(t.nextRunAt)">{{ fromNow(t.nextRunAt) }}</span></template>
                  </span>
                </div>
              </div>
              <div class="flex shrink-0 items-center gap-1">
                <Switch
                  :model-value="t.enabled"
                  :disabled="toggling[t.id]"
                  :aria-label="t.enabled ? $t('common.disable') : $t('common.enable')"
                  @update:model-value="toggle(t, $event)"
                />
                <Button
                  variant="ghost"
                  size="icon"
                  class="text-primary size-8"
                  :aria-label="$t('tasks.list.runNow')"
                  :title="$t('tasks.list.runNow')"
                  :disabled="running[t.id]"
                  @click="runNow(t)"
                >
                  <Play />
                </Button>
                <DropdownMenu>
                  <DropdownMenuTrigger as-child>
                    <Button variant="ghost" size="icon" class="size-8" :aria-label="$t('common.actions')"><EllipsisVertical /></Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end" class="w-44">
                    <DropdownMenuItem :disabled="running[t.id]" @select="runNow(t, true)"><FlaskConical />{{ $t('runs.dryRun') }}</DropdownMenuItem>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem @select="router.push(`/tasks/${t.id}`)"><Pencil />{{ $t('common.edit') }}</DropdownMenuItem>
                    <DropdownMenuItem @select="clone(t)"><Copy />{{ $t('tasks.list.clone') }}</DropdownMenuItem>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem variant="destructive" @select="remove(t)"><Trash2 />{{ $t('common.delete') }}</DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              </div>
            </div>
            <div v-if="t.healthCheck?.enabled" class="flex flex-wrap items-center gap-1.5 text-xs">
              <ToneBadge :tone="healthTone(t)">{{ healthLabel(t) }}</ToneBadge>
              <span v-if="t.healthStatus?.consecutiveFailures" class="text-muted-foreground tabular-nums">{{ t.healthStatus.consecutiveFailures }}×</span>
              <span v-if="cooldownActive(t)" class="text-muted-foreground" :title="fmtTime(t.healthStatus?.cooldownUntil)">
                {{ $t('health.history.cooldownEnds', { time: fromNow(t.healthStatus?.cooldownUntil) }) }}
              </span>
            </div>
            <div class="flex items-center justify-between gap-2 border-t pt-2 text-xs">
              <span class="text-muted-foreground">{{ $t('tasks.list.colLastRun') }}</span>
              <button v-if="t.lastRun" type="button" class="flex items-center gap-2 text-right" @click="openRun(t.lastRun.id)">
                <StatusBadge :status="t.lastRun.status" />
                <span class="text-muted-foreground">{{ fromNow(t.lastRun.finishedAt || t.lastRun.startedAt || t.lastRun.createdAt) }}</span>
              </button>
              <span v-else class="text-muted-foreground">{{ $t('tasks.list.neverRun') }}</span>
            </div>
          </div>
        </div>

        <!-- 桌面端表格 -->
        <div class="hidden md:block">
          <Table>
            <TableHeader>
              <TableRow class="bg-muted/30 hover:bg-muted/30">
                <TableHead class="pl-5">{{ $t('common.name') }}</TableHead>
                <TableHead class="w-16">{{ $t('common.enable') }}</TableHead>
                <TableHead class="hidden lg:table-cell">{{ $t('tasks.schedule') }}</TableHead>
                <TableHead>{{ $t('tasks.ipType') }}</TableHead>
                <TableHead class="hidden text-center xl:table-cell">{{ $t('tasks.list.colTargets') }}</TableHead>
                <TableHead class="hidden xl:table-cell">{{ $t('tasks.list.colNextRun') }}</TableHead>
                <TableHead>{{ $t('tasks.list.colLastRun') }}</TableHead>
                <TableHead class="w-28 pr-5 text-right">{{ $t('common.actions') }}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-for="t in tasks" :key="t.id">
                <TableCell class="min-w-36 whitespace-normal wrap-anywhere pl-5">
                  <div class="flex flex-wrap items-center gap-2">
                    <router-link :to="`/tasks/${t.id}`" class="line-clamp-2 font-medium hover:underline" :title="t.name">{{ t.name }}</router-link>
                    <StatusBadge v-if="t.running" status="running" />
                  </div>
                  <div class="text-muted-foreground mt-1 flex flex-wrap items-center gap-1.5 text-xs lg:hidden">
                    <span>{{ t.cron ? describeCron(t.cron) : $t('cron.presets.manual') }}</span>
                    <span v-if="t.nextRunAt && t.enabled" :title="fmtTime(t.nextRunAt)">· {{ fromNow(t.nextRunAt) }}</span>
                  </div>
                  <div v-if="t.healthCheck?.enabled" class="mt-1 flex flex-wrap items-center gap-1.5 text-xs">
                    <ToneBadge :tone="healthTone(t)">{{ healthLabel(t) }}</ToneBadge>
                    <span v-if="t.healthStatus?.consecutiveFailures" class="text-muted-foreground tabular-nums">{{ t.healthStatus.consecutiveFailures }}×</span>
                    <span v-if="cooldownActive(t)" class="text-muted-foreground truncate" :title="fmtTime(t.healthStatus?.cooldownUntil)">
                      {{ $t('health.history.cooldownEnds', { time: fromNow(t.healthStatus?.cooldownUntil) }) }}
                    </span>
                  </div>
                </TableCell>
                <TableCell>
                  <Switch
                    :model-value="t.enabled"
                    :disabled="toggling[t.id]"
                    :aria-label="t.enabled ? $t('common.disable') : $t('common.enable')"
                    @update:model-value="toggle(t, $event)"
                  />
                </TableCell>
                <TableCell class="hidden lg:table-cell">
                  <span v-if="!t.cron" class="text-muted-foreground">{{ $t('cron.presets.manual') }}</span>
                  <Tooltip v-else>
                    <TooltipTrigger as-child><span class="cursor-default">{{ describeCron(t.cron) }}</span></TooltipTrigger>
                    <TooltipContent class="font-mono">{{ t.cron }}</TooltipContent>
                  </Tooltip>
                  <div v-if="t.nextRunAt && t.enabled" class="text-muted-foreground mt-0.5 text-xs xl:hidden" :title="fmtTime(t.nextRunAt)">
                    {{ fromNow(t.nextRunAt) }}
                  </div>
                </TableCell>
                <TableCell><ToneBadge>{{ ipTypeLabel[t.ipType] ?? t.ipType }}</ToneBadge></TableCell>
                <TableCell class="hidden text-center tabular-nums xl:table-cell">{{ t.targets?.length ?? 0 }}</TableCell>
                <TableCell class="text-muted-foreground hidden text-xs xl:table-cell">
                  <span v-if="t.nextRunAt && t.enabled" :title="fmtTime(t.nextRunAt)">{{ fromNow(t.nextRunAt) }}</span>
                  <span v-else>-</span>
                </TableCell>
                <TableCell>
                  <button v-if="t.lastRun" type="button" class="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-left" @click="openRun(t.lastRun.id)">
                    <StatusBadge :status="t.lastRun.status" />
                    <span class="text-muted-foreground text-xs">{{ fromNow(t.lastRun.finishedAt || t.lastRun.startedAt || t.lastRun.createdAt) }}</span>
                  </button>
                  <span v-else class="text-muted-foreground text-xs">{{ $t('tasks.list.neverRun') }}</span>
                </TableCell>
                <TableCell class="pr-5">
                  <div class="flex items-center justify-end gap-1">
                    <Tooltip>
                      <TooltipTrigger as-child>
                        <Button variant="ghost" size="icon" class="text-primary size-8" :aria-label="$t('tasks.list.runNow')" :disabled="running[t.id]" @click="runNow(t)">
                          <Play />
                        </Button>
                      </TooltipTrigger>
                      <TooltipContent>{{ $t('tasks.list.runNow') }}</TooltipContent>
                    </Tooltip>
                    <DropdownMenu>
                      <DropdownMenuTrigger as-child>
                        <Button variant="ghost" size="icon" class="size-8" :aria-label="$t('common.actions')"><EllipsisVertical /></Button>
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end" class="w-44">
                        <DropdownMenuItem :disabled="running[t.id]" @select="runNow(t, true)"><FlaskConical />{{ $t('runs.dryRun') }}</DropdownMenuItem>
                        <DropdownMenuSeparator />
                        <DropdownMenuItem @select="router.push(`/tasks/${t.id}`)"><Pencil />{{ $t('common.edit') }}</DropdownMenuItem>
                        <DropdownMenuItem @select="clone(t)"><Copy />{{ $t('tasks.list.clone') }}</DropdownMenuItem>
                        <DropdownMenuSeparator />
                        <DropdownMenuItem variant="destructive" @select="remove(t)"><Trash2 />{{ $t('common.delete') }}</DropdownMenuItem>
                      </DropdownMenuContent>
                    </DropdownMenu>
                  </div>
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </div>
      </template>
    </Card>

    <RunSheet v-model="sheetOpen" :run-id="sheetRunId" @done="load(true)" />
  </div>
</template>
