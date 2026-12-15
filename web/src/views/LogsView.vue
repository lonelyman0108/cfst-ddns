<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RefreshCw, Search, Table2, Terminal } from '@lucide/vue'
import { systemApi } from '@/api'
import type { LogLine } from '@/api/types'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import LogPanel from '@/components/LogPanel.vue'
import PageHeader from '@/components/PageHeader.vue'
import ToneBadge from '@/components/ToneBadge.vue'
import { fmtTime, type Tone } from '@/utils/format'

const { t } = useI18n()
const lines = ref<LogLine[]>([])
const loading = ref(false)
const level = ref('ALL')
const keyword = ref('')
const limit = ref('500')
const auto = ref(false)
const view = ref<'terminal' | 'table'>('terminal')

let timer: ReturnType<typeof setInterval> | undefined

async function load(silent = false) {
  if (!silent) loading.value = true
  try {
    const r = await systemApi.logs(Number(limit.value), silent)
    lines.value = r.lines ?? []
  } catch {
    /* 已提示 */
  } finally {
    if (!silent) loading.value = false
  }
}

const LEVELS = ['DEBUG', 'INFO', 'WARN', 'ERROR']
const levelRank = (l: string) => {
  const i = LEVELS.indexOf((l || '').toUpperCase().replace('WARNING', 'WARN'))
  return i < 0 ? 1 : i
}

const filtered = computed(() => {
  const min = level.value !== 'ALL' ? levelRank(level.value) : -1
  const kw = keyword.value.trim().toLowerCase()
  return lines.value.filter((l) => {
    if (min >= 0 && levelRank(l.level) < min) return false
    if (kw && !l.message.toLowerCase().includes(kw)) return false
    return true
  })
})

// 终端视图：按级别加上 ✗ / ! 前缀以便着色
const text = computed(() =>
  filtered.value
    .map((l) => {
      const r = levelRank(l.level)
      const mark = r === 3 ? '✗ ' : r === 2 ? '! ' : ''
      return `${fmtTime(l.time)} ${mark}${(l.level || '').toUpperCase().padEnd(5)} ${l.message}`
    })
    .join('\n'),
)

function levelTone(l: string): Tone {
  return (['neutral', 'info', 'warning', 'danger'] as Tone[])[levelRank(l)] ?? 'info'
}

watch(auto, (v) => {
  clearInterval(timer)
  if (v) {
    load(true)
    timer = setInterval(() => {
      if (document.visibilityState === 'visible') load(true)
    }, 3000)
  }
})

onMounted(() => load())
onBeforeUnmount(() => clearInterval(timer))

function setView(v: unknown) {
  view.value = v === 'table' ? 'table' : 'terminal'
}
function setLimit(v: unknown) {
  limit.value = String(v)
  load()
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <PageHeader :title="t('logs.title')" :description="t('logs.description')">
      <Tabs :model-value="view" @update:model-value="setView">
        <TabsList class="h-8">
          <TabsTrigger value="terminal" class="text-xs"><Terminal class="size-3.5" />{{ t('logs.terminal') }}</TabsTrigger>
          <TabsTrigger value="table" class="text-xs"><Table2 class="size-3.5" />{{ t('logs.table') }}</TabsTrigger>
        </TabsList>
      </Tabs>
      <div class="bg-card inline-flex h-8 items-center overflow-hidden rounded-md border text-xs">
        <Tooltip>
          <TooltipTrigger as-child>
            <button
              type="button"
              class="hover:bg-accent/60 flex h-full items-center gap-1.5 px-2.5 font-medium transition-colors"
              :aria-pressed="auto"
              @click="auto = !auto"
            >
              <span class="relative flex size-2">
                <span v-if="auto" class="bg-success absolute inline-flex h-full w-full animate-ping rounded-full opacity-75" />
                <span :class="['relative inline-flex size-2 rounded-full', auto ? 'bg-success' : 'bg-muted-foreground/40']" />
              </span>
              <span :class="auto ? 'text-foreground' : 'text-muted-foreground'">{{ auto ? t('logs.liveOn') : t('logs.liveOff') }}</span>
            </button>
          </TooltipTrigger>
          <TooltipContent>{{ auto ? t('logs.liveOnTip') : t('logs.liveOffTip') }}</TooltipContent>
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

    <div class="flex flex-wrap items-center gap-2">
      <Select v-model="level">
        <SelectTrigger class="w-[calc(50%-0.25rem)] sm:w-36"><SelectValue /></SelectTrigger>
        <SelectContent>
          <SelectItem value="ALL">{{ t('logs.allLevels') }}</SelectItem>
          <SelectItem value="DEBUG">{{ t('logs.atLeast', { level: 'DEBUG' }) }}</SelectItem>
          <SelectItem value="INFO">{{ t('logs.atLeast', { level: 'INFO' }) }}</SelectItem>
          <SelectItem value="WARN">{{ t('logs.atLeast', { level: 'WARN' }) }}</SelectItem>
          <SelectItem value="ERROR">{{ t('logs.only', { level: 'ERROR' }) }}</SelectItem>
        </SelectContent>
      </Select>
      <Select :model-value="limit" @update:model-value="setLimit">
        <SelectTrigger class="w-[calc(50%-0.25rem)] sm:w-32"><SelectValue /></SelectTrigger>
        <SelectContent>
          <SelectItem v-for="n in ['200', '500', '1000', '2000']" :key="n" :value="n">{{ t('logs.recent', { n }) }}</SelectItem>
        </SelectContent>
      </Select>
      <div class="relative min-w-0 basis-full sm:basis-auto">
        <Search class="text-muted-foreground absolute top-1/2 left-2.5 size-4 -translate-y-1/2" />
        <Input v-model="keyword" :placeholder="t('logs.keyword')" class="w-full pl-8 sm:w-56" />
      </div>
      <span class="text-muted-foreground ml-auto text-xs tabular-nums">{{ t('logs.count', { shown: filtered.length, total: lines.length }) }}</span>
    </div>

    <LogPanel v-if="view === 'terminal'" :text="text" :live="auto" title="cfst-ddns · app.log" height="max(320px, calc(100dvh - 300px))" />
    <Card v-else class="gap-0 overflow-hidden py-0">
      <div class="overflow-y-auto" style="max-height: max(320px, calc(100dvh - 300px))">
        <Table>
          <TableHeader class="bg-card sticky top-0">
            <TableRow>
              <TableHead class="hidden w-44 pl-5 md:table-cell">{{ t('logs.time') }}</TableHead>
              <TableHead class="w-20 pl-4 md:w-24 md:pl-2">{{ t('logs.level') }}</TableHead>
              <TableHead class="pr-4 sm:pr-5">{{ t('logs.message') }}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-for="(l, i) in filtered" :key="i">
              <TableCell class="hidden pl-5 font-mono text-code tabular-nums md:table-cell">{{ fmtTime(l.time) }}</TableCell>
              <TableCell class="pl-4 align-top md:pl-2 md:align-middle"><ToneBadge :tone="levelTone(l.level)">{{ (l.level || '').toUpperCase() }}</ToneBadge></TableCell>
              <TableCell class="min-w-0 pr-4 font-mono text-code break-all sm:pr-5">
                <div class="text-muted-foreground mb-0.5 text-xs tabular-nums md:hidden">{{ fmtTime(l.time) }}</div>
                <div class="whitespace-pre-wrap">{{ l.message }}</div>
              </TableCell>
            </TableRow>
            <TableRow v-if="!filtered.length">
              <TableCell colspan="3" class="text-muted-foreground py-10 text-center">{{ t('logs.empty') }}</TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </div>
    </Card>
  </div>
</template>
