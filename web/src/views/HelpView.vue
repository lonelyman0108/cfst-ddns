<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  ArrowRight,
  Bell,
  Check,
  ChevronRight,
  CircleHelp,
  Clock,
  CloudDownload,
  CloudOff,
  DatabaseBackup,
  Download,
  FileInput,
  FlaskConical,
  Gauge,
  HardDrive,
  Hash,
  KeyRound,
  ListPlus,
  Network,
  Play,
  Rocket,
  Search,
  Send,
  ShieldCheck,
  SlidersHorizontal,
  TriangleAlert,
  UserRoundKey,
  Webhook,
  X,
} from '@lucide/vue'
import { onboardingApi } from '@/api'
import type { OnboardingState } from '@/api'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'
import { Input } from '@/components/ui/input'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import CodeBlock from '@/components/CodeBlock.vue'
import EmptyState from '@/components/EmptyState.vue'
import PageHeader from '@/components/PageHeader.vue'
import SectionNav from '@/components/SectionNav.vue'
import ToneBadge from '@/components/ToneBadge.vue'
import { HELP_SECTIONS } from '@/components/help/sections'
import type { Tone } from '@/utils/format'

type ParamCategory = 'all' | 'latency' | 'download' | 'httping' | 'ip'
type StepKey = keyof OnboardingState

const route = useRoute()
const router = useRouter()
const { t } = useI18n()

const search = ref('')
const paramCategory = ref<ParamCategory>('all')
const onboarding = ref<OnboardingState | null>(null)

const STEPS: { key: StepKey; to: string; icon: typeof CloudDownload }[] = [
  { key: 'cfst', to: '/cfst', icon: CloudDownload },
  { key: 'account', to: '/accounts', icon: UserRoundKey },
  { key: 'notifier', to: '/notifiers', icon: Bell },
  { key: 'task', to: '/tasks/new', icon: ListPlus },
  { key: 'run', to: '/tasks', icon: Play },
]

interface ParamItem {
  flag: string
  key: string
  category: Exclude<ParamCategory, 'all'>
  name: string
  def: string
  desc: string
}

const ALL_PARAMS = computed<ParamItem[]>(() => {
  const off = t('help.defaults.off')
  const rows: [string, string, Exclude<ParamCategory, 'all'>, string][] = [
    ['-n', 'n', 'latency', '200'],
    ['-t', 't', 'latency', '4'],
    ['-tp', 'tp', 'latency', '443'],
    ['-tl', 'tl', 'latency', '9999 ms'],
    ['-tll', 'tll', 'latency', '0 ms'],
    ['-tlr', 'tlr', 'latency', '1'],
    ['-dn', 'dn', 'download', '10'],
    ['-dt', 'dt', 'download', t('help.defaults.seconds', { n: 10 })],
    ['-sl', 'sl', 'download', '0 MB/s'],
    ['-dd', 'dd', 'download', off],
    ['-url', 'url', 'httping', t('help.defaults.builtin')],
    ['-httping', 'httping', 'httping', off],
    ['-httping-code', 'httpingCode', 'httping', '200/301/302'],
    ['-cfcolo', 'cfcolo', 'httping', '—'],
    ['-allip', 'allip', 'ip', off],
    ['-f', 'f', 'ip', t('help.defaults.cfstBuiltinIp')],
  ]
  return rows.map(([flag, key, category, def]) => ({
    flag,
    key,
    category,
    def,
    name: t(`help.params.${key}.name`),
    desc: t(`help.params.${key}.desc`),
  }))
})

const searchQuery = computed(() => search.value.trim().toLowerCase())

const paramsMatchedBySearch = computed(() => {
  const q = searchQuery.value
  if (!q) return ALL_PARAMS.value
  return ALL_PARAMS.value.filter(
    (p) =>
      p.flag.toLowerCase().includes(q) ||
      p.name.toLowerCase().includes(q) ||
      p.desc.toLowerCase().includes(q) ||
      p.def.toLowerCase().includes(q),
  )
})

const PARAM_CATS = computed<{ id: ParamCategory; label: string; count: number }[]>(() => {
  const src = paramsMatchedBySearch.value
  return [
    { id: 'all', label: t('help.paramCats.all'), count: src.length },
    { id: 'latency', label: t('help.paramCats.latency'), count: src.filter((p) => p.category === 'latency').length },
    { id: 'download', label: t('help.paramCats.download'), count: src.filter((p) => p.category === 'download').length },
    { id: 'httping', label: t('help.paramCats.httping'), count: src.filter((p) => p.category === 'httping').length },
    { id: 'ip', label: t('help.paramCats.ip'), count: src.filter((p) => p.category === 'ip').length },
  ]
})

const filteredParams = computed(() => {
  if (paramCategory.value === 'all') return paramsMatchedBySearch.value
  return paramsMatchedBySearch.value.filter((p) => p.category === paramCategory.value)
})

interface FaqItem {
  key: string
  category: 'network' | 'speed' | 'ops'
  tone: Tone
  icon: typeof Network
}

const FAQ_META: FaqItem[] = [
  { key: 'hostNetwork', category: 'network', tone: 'info', icon: Network },
  { key: 'lowLatency', category: 'network', tone: 'warning', icon: Gauge },
  { key: 'zeroSpeed', category: 'speed', tone: 'warning', icon: TriangleAlert },
  { key: 'neverEnds', category: 'speed', tone: 'warning', icon: Clock },
  { key: 'downloadFailed', category: 'network', tone: 'danger', icon: CloudOff },
  { key: 'dryRun', category: 'ops', tone: 'primary', icon: FlaskConical },
  { key: 'forgotPassword', category: 'ops', tone: 'neutral', icon: KeyRound },
]

const filteredFaq = computed(() => {
  const q = searchQuery.value
  if (!q) return FAQ_META
  return FAQ_META.filter((f) => {
    const title = t(`help.faq.${f.key}.q`).toLowerCase()
    const ans = t(`help.faq.${f.key}.a`).toLowerCase()
    const cat = t(`help.faqCats.${f.category}`).toLowerCase()
    const extra = f.key === 'forgotPassword' ? 'docker reset-password cli' : ''
    return title.includes(q) || ans.includes(q) || cat.includes(q) || extra.includes(q)
  })
})

const faqOpen = reactive<Record<string, boolean>>({
  hostNetwork: true,
  forgotPassword: false,
})

const allFaqOpen = computed(() => filteredFaq.value.length > 0 && filteredFaq.value.every((f) => faqOpen[f.key]))

function toggleAllFaq() {
  const next = !allFaqOpen.value
  for (const f of filteredFaq.value) faqOpen[f.key] = next
}

function jumpToSection(id: string) {
  const el = document.getElementById(id)
  if (!el) return
  window.scrollTo({ top: el.getBoundingClientRect().top + window.scrollY - 72, behavior: 'smooth' })
}

watch(searchQuery, (q) => {
  if (q) {
    for (const f of filteredFaq.value) faqOpen[f.key] = true
    if (paramCategory.value !== 'all' && filteredParams.value.length === 0 && paramsMatchedBySearch.value.length > 0) {
      paramCategory.value = 'all'
    }
  }
})

const helpMounted = ref(false)
watch(
  () => route.query.faq,
  (raw) => {
    const qFaq = typeof raw === 'string' ? raw : ''
    if (!qFaq) return
    if (qFaq !== 'hostNetwork') faqOpen.hostNetwork = false
    faqOpen[qFaq] = true
    if (helpMounted.value) {
      nextTick(() => jumpToSection('faq'))
    }
  },
  { immediate: true },
)

const sections = computed(() => HELP_SECTIONS.map((s) => ({ ...s, title: t(s.title) })))

const RESET_CMD = computed(() => `docker exec cfst-ddns cfst-ddns reset-password -username admin -password ${t('help.newPassword')}`)
const RESET_BIN = computed(() => `./cfst-ddns reset-password -data ./data -username admin -password ${t('help.newPassword')}`)
const HOOK_CMD = computed(
  () => `curl -X POST "${window.location.origin}/api/hooks/tasks/<${t('help.webhook.taskId')}>/run?token=<${t('help.webhook.token')}>"`,
)

onMounted(() => {
  helpMounted.value = true
  onboardingApi
    .state()
    .then((s) => (onboarding.value = s))
    .catch(() => {})
})
</script>

<template>
  <div class="mx-auto flex w-full max-w-5xl flex-col gap-4">
    <PageHeader :title="t('nav.help')" :description="t('help.description')">
      <div class="relative w-full sm:w-64">
        <Search class="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2" />
        <Input
          v-model="search"
          :placeholder="t('help.searchPlaceholder')"
          class="h-8 pr-8 pl-8 text-xs"
        />
        <button
          v-if="search"
          type="button"
          class="text-muted-foreground hover:text-foreground absolute inset-y-0 right-0 flex w-8 items-center justify-center"
          :aria-label="t('common.clear')"
          @click="search = ''"
        >
          <X class="size-3.5" />
        </button>
      </div>
    </PageHeader>

    <SectionNav :sections="sections">
      <!-- 搜索结果实时汇总栏 -->
      <div
        v-if="searchQuery"
        class="bg-muted/40 flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3.5 py-2 text-xs"
      >
        <div class="flex flex-wrap items-center gap-2">
          <Search class="text-primary size-3.5 shrink-0" />
          <span>{{ t('help.searchSummary', { params: paramsMatchedBySearch.length, faq: filteredFaq.length }) }}</span>
        </div>
        <div class="flex flex-wrap items-center gap-1.5">
          <Button
            v-if="paramsMatchedBySearch.length"
            variant="outline"
            size="sm"
            class="h-6 px-2 text-xs"
            @click="jumpToSection('cfst-params')"
          >
            {{ t('help.jumpParams') }}
          </Button>
          <Button
            v-if="filteredFaq.length"
            variant="outline"
            size="sm"
            class="h-6 px-2 text-xs"
            @click="jumpToSection('faq')"
          >
            {{ t('help.jumpFaq') }}
          </Button>
          <Button variant="ghost" size="sm" class="h-6 px-2 text-xs" @click="search = ''">
            {{ t('common.clear') }}
          </Button>
        </div>
      </div>

      <!-- 1. 快速入门 -->
      <Card id="quick-start" class="scroll-mt-20">
        <CardHeader class="border-b">
          <CardTitle class="flex items-center gap-2">
            <Rocket class="text-primary size-4 shrink-0" />{{ t('help.sections.quickStart') }}
          </CardTitle>
          <CardDescription>{{ t('help.quickStartDesc') }}</CardDescription>
          <CardAction class="self-center">
            <Button size="sm" @click="router.push('/welcome')">{{ t('help.openWizard') }}<ArrowRight /></Button>
          </CardAction>
        </CardHeader>
        <CardContent>
          <ol class="grid grid-cols-1 gap-2">
            <li v-for="(s, i) in STEPS" :key="s.key">
              <router-link
                :to="s.to"
                class="hover:bg-accent/50 group flex items-center gap-3 rounded-lg border px-3 py-2.5 transition-colors"
              >
                <span
                  :class="[
                    'flex size-7 shrink-0 items-center justify-center rounded-full text-xs font-semibold tabular-nums',
                    onboarding?.[s.key] ? 'bg-success/15 text-success' : 'bg-muted text-muted-foreground',
                  ]"
                >
                  <Check v-if="onboarding?.[s.key]" class="size-3.5" />
                  <template v-else>{{ i + 1 }}</template>
                </span>
                <div class="bg-primary/10 text-primary hidden size-8 shrink-0 items-center justify-center rounded-lg sm:flex">
                  <component :is="s.icon" class="size-4" />
                </div>
                <div class="min-w-0 flex-1">
                  <div class="flex flex-wrap items-center gap-1.5 text-sm font-medium">
                    <span>{{ t(`help.steps.${s.key}.title`) }}</span>
                    <ToneBadge v-if="onboarding?.[s.key]" tone="success">{{ t('help.stepDone') }}</ToneBadge>
                  </div>
                  <p class="text-muted-foreground mt-0.5 text-xs leading-relaxed">{{ t(`help.steps.${s.key}.text`) }}</p>
                </div>
                <ChevronRight class="text-muted-foreground size-4 shrink-0 transition-transform group-hover:translate-x-0.5" />
              </router-link>
            </li>
          </ol>
        </CardContent>
      </Card>

      <!-- 2. cfst 测速参数 -->
      <Card id="cfst-params" class="scroll-mt-20 gap-0 pb-0">
        <CardHeader class="pb-3">
          <CardTitle class="flex items-center gap-2">
            <SlidersHorizontal class="text-primary size-4 shrink-0" />{{ t('help.sections.cfstParams') }}
            <ToneBadge tone="neutral" class="tabular-nums">{{ filteredParams.length }}</ToneBadge>
          </CardTitle>
          <CardDescription>{{ t('help.paramsIntro') }}</CardDescription>
          <div class="mt-2 flex flex-wrap gap-1.5">
            <button
              v-for="cat in PARAM_CATS"
              :key="cat.id"
              type="button"
              :class="[
                'inline-flex h-7 items-center gap-1.5 rounded-md border px-2.5 text-xs transition-colors',
                paramCategory === cat.id
                  ? 'border-primary/50 bg-primary/10 text-primary font-medium'
                  : 'text-muted-foreground hover:bg-accent hover:text-foreground',
              ]"
              @click="paramCategory = cat.id"
            >
              <span>{{ cat.label }}</span>
              <span class="text-[11px] opacity-75 tabular-nums">{{ cat.count }}</span>
            </button>
          </div>
        </CardHeader>
        <CardContent class="border-t p-0">
          <EmptyState
            v-if="!filteredParams.length"
            :icon="Search"
            compact
            :title="t('help.searchEmptyTitle')"
            :description="t('help.searchEmptyDesc')"
          >
            <Button variant="outline" size="sm" @click="(search = ''), (paramCategory = 'all')">{{ t('common.resetFilter') }}</Button>
          </EmptyState>
          <Table v-else>
            <TableHeader>
              <TableRow>
                <TableHead class="pl-4 sm:pl-5">{{ t('help.paramCols.flag') }}</TableHead>
                <TableHead class="hidden sm:table-cell">{{ t('help.paramCols.name') }}</TableHead>
                <TableHead class="hidden sm:table-cell">{{ t('help.paramCols.def') }}</TableHead>
                <TableHead class="pr-4 sm:pr-5">{{ t('help.paramCols.desc') }}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-for="p in filteredParams" :key="p.flag">
                <TableCell class="pl-4 align-top whitespace-normal sm:pl-5 sm:align-middle">
                  <code class="bg-muted rounded px-1.5 py-0.5 font-mono text-code whitespace-nowrap">{{ p.flag }}</code>
                  <div class="mt-1 text-xs font-medium sm:hidden">{{ p.name }}</div>
                  <div class="text-muted-foreground text-xs sm:hidden">{{ p.def }}</div>
                </TableCell>
                <TableCell class="hidden min-w-24 font-medium whitespace-normal sm:table-cell">{{ p.name }}</TableCell>
                <TableCell class="hidden min-w-20 whitespace-nowrap sm:table-cell">
                  <ToneBadge tone="neutral" class="font-mono">{{ p.def }}</ToneBadge>
                </TableCell>
                <TableCell class="text-muted-foreground min-w-0 pr-4 align-top whitespace-normal break-words sm:min-w-36 sm:pr-5 sm:align-middle">{{ p.desc }}</TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </CardContent>
      </Card>

      <!-- 3. 常见问题 -->
      <Card id="faq" class="scroll-mt-20">
        <CardHeader class="border-b">
          <CardTitle class="flex items-center gap-2">
            <CircleHelp class="text-primary size-4 shrink-0" />{{ t('help.sections.faq') }}
            <ToneBadge tone="neutral" class="tabular-nums">{{ filteredFaq.length }}</ToneBadge>
          </CardTitle>
          <CardDescription>{{ t('help.faqDesc') }}</CardDescription>
          <CardAction v-if="filteredFaq.length" class="self-center">
            <Button variant="ghost" size="sm" class="h-7 px-2 text-xs" @click="toggleAllFaq">
              {{ allFaqOpen ? t('help.collapseAll') : t('help.expandAll') }}
            </Button>
          </CardAction>
        </CardHeader>
        <CardContent>
          <EmptyState
            v-if="!filteredFaq.length"
            :icon="Search"
            compact
            :title="t('help.searchEmptyTitle')"
            :description="t('help.searchEmptyDesc')"
          >
            <Button variant="outline" size="sm" @click="search = ''">{{ t('common.resetFilter') }}</Button>
          </EmptyState>
          <div v-else class="divide-y rounded-lg border">
            <Collapsible v-for="f in filteredFaq" :key="f.key" v-model:open="faqOpen[f.key]">
              <CollapsibleTrigger as-child>
                <button
                  type="button"
                  class="hover:bg-accent/40 flex w-full items-center gap-2.5 px-3.5 py-3 text-left transition-colors"
                >
                  <component :is="f.icon" class="text-muted-foreground size-4 shrink-0" />
                  <span class="min-w-0 flex-1 text-sm font-medium">{{ t(`help.faq.${f.key}.q`) }}</span>
                  <ToneBadge :tone="f.tone" class="hidden shrink-0 sm:inline-flex">{{ t(`help.faqCats.${f.category}`) }}</ToneBadge>
                  <ChevronRight :class="['text-muted-foreground size-4 shrink-0 transition-transform duration-150', faqOpen[f.key] && 'rotate-90']" />
                </button>
              </CollapsibleTrigger>
              <CollapsibleContent class="bg-muted/15 border-t px-3.5 py-3">
                <p class="text-muted-foreground text-sm leading-relaxed">{{ t(`help.faq.${f.key}.a`) }}</p>
                <div v-if="f.key === 'forgotPassword'" class="mt-3 grid grid-cols-1 gap-2.5">
                  <CodeBlock label="Docker" :code="RESET_CMD" />
                  <CodeBlock :label="t('help.binaryLabel')" :code="RESET_BIN" />
                </div>
              </CollapsibleContent>
            </Collapsible>
          </div>
        </CardContent>
      </Card>

      <!-- 4. Webhook 外部触发 -->
      <Card id="webhook" class="scroll-mt-20">
        <CardHeader class="border-b">
          <CardTitle class="flex items-center gap-2">
            <Webhook class="text-primary size-4 shrink-0" />{{ t('help.sections.webhook') }}
          </CardTitle>
          <CardDescription>{{ t('help.webhook.intro') }}</CardDescription>
          <CardAction class="self-center">
            <Button variant="outline" size="sm" @click="router.push('/settings#webhook')">
              {{ t('help.webhook.goSettings') }}<ArrowRight />
            </Button>
          </CardAction>
        </CardHeader>
        <CardContent class="grid grid-cols-1 gap-3 text-sm">
          <CodeBlock label="cURL" :code="HOOK_CMD" />
          <div class="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
            <div class="flex items-start gap-2.5 rounded-lg border p-3">
              <Send class="text-primary mt-0.5 size-4 shrink-0" />
              <div class="min-w-0">
                <div class="text-xs font-medium">{{ t('help.webhook.refMethodTitle') }}</div>
                <p class="text-muted-foreground mt-0.5 text-xs">{{ t('help.webhook.refMethodDesc') }}</p>
              </div>
            </div>
            <div class="flex items-start gap-2.5 rounded-lg border p-3">
              <ShieldCheck class="text-primary mt-0.5 size-4 shrink-0" />
              <div class="min-w-0">
                <div class="text-xs font-medium">{{ t('help.webhook.refAuthTitle') }}</div>
                <p class="text-muted-foreground mt-0.5 text-xs">{{ t('help.webhook.tipToken') }}</p>
              </div>
            </div>
            <div class="flex items-start gap-2.5 rounded-lg border p-3">
              <Hash class="text-primary mt-0.5 size-4 shrink-0" />
              <div class="min-w-0">
                <div class="text-xs font-medium">{{ t('help.webhook.refTaskTitle') }}</div>
                <p class="text-muted-foreground mt-0.5 text-xs">{{ t('help.webhook.tipTaskId') }}</p>
              </div>
            </div>
            <div class="flex items-start gap-2.5 rounded-lg border p-3">
              <Play class="text-primary mt-0.5 size-4 shrink-0" />
              <div class="min-w-0">
                <div class="text-xs font-medium">{{ t('help.webhook.refRespTitle') }}</div>
                <p class="text-muted-foreground mt-0.5 text-xs">
                  <i18n-t keypath="help.webhook.tipResponse">
                    <template #json><code class="text-foreground">{"runId": 123}</code></template>
                  </i18n-t>
                </p>
              </div>
            </div>
          </div>
        </CardContent>
      </Card>

      <!-- 5. 备份与迁移 -->
      <Card id="backup" class="scroll-mt-20">
        <CardHeader class="border-b">
          <CardTitle class="flex items-center gap-2">
            <DatabaseBackup class="text-primary size-4 shrink-0" />{{ t('help.sections.backup') }}
          </CardTitle>
          <CardDescription>{{ t('help.backup.desc') }}</CardDescription>
        </CardHeader>
        <CardContent>
          <div class="grid grid-cols-1 gap-3 md:grid-cols-3">
            <!-- JSON 备份 -->
            <div class="flex flex-col justify-between gap-3 rounded-lg border p-3.5">
              <div>
                <div class="mb-2 flex items-center gap-2">
                  <div class="bg-primary/10 text-primary flex size-8 shrink-0 items-center justify-center rounded-lg">
                    <Download class="size-4" />
                  </div>
                  <div class="text-sm font-medium">{{ t('help.backup.cardJsonTitle') }}</div>
                </div>
                <p class="text-muted-foreground text-xs leading-relaxed">
                  <i18n-t keypath="help.backup.export">
                    <template #secret><strong class="text-foreground">{{ t('help.backup.plaintext') }}</strong></template>
                  </i18n-t>
                </p>
                <p class="text-muted-foreground mt-1.5 text-xs leading-relaxed">{{ t('help.backup.restore') }}</p>
              </div>
              <Button variant="outline" size="sm" class="w-full" @click="router.push('/settings#backup')">
                {{ t('help.backup.backupRestore') }}<ArrowRight />
              </Button>
            </div>

            <!-- 完整目录迁移 -->
            <div class="flex flex-col justify-between gap-3 rounded-lg border p-3.5">
              <div>
                <div class="mb-2 flex items-center gap-2">
                  <div class="bg-info/10 text-info flex size-8 shrink-0 items-center justify-center rounded-lg">
                    <HardDrive class="size-4" />
                  </div>
                  <div class="text-sm font-medium">{{ t('help.backup.cardDirTitle') }}</div>
                </div>
                <p class="text-muted-foreground text-xs leading-relaxed">
                  <i18n-t keypath="help.backup.copyData">
                    <template #dir><code class="text-foreground">data/</code></template>
                    <template #key><code class="text-foreground">secret.key</code></template>
                    <template #env><code class="text-foreground">CFST_DDNS_SECRET</code></template>
                  </i18n-t>
                </p>
              </div>
              <Button variant="outline" size="sm" class="w-full" @click="router.push('/settings#system')">
                {{ t('help.backup.viewDataDir') }}<ArrowRight />
              </Button>
            </div>

            <!-- v1 旧版升级 -->
            <div class="flex flex-col justify-between gap-3 rounded-lg border p-3.5">
              <div>
                <div class="mb-2 flex items-center gap-2">
                  <div class="bg-muted text-muted-foreground flex size-8 shrink-0 items-center justify-center rounded-lg">
                    <FileInput class="size-4" />
                  </div>
                  <div class="text-sm font-medium">{{ t('help.backup.cardLegacyTitle') }}</div>
                </div>
                <p class="text-muted-foreground text-xs leading-relaxed">{{ t('help.backup.legacy') }}</p>
              </div>
              <Button variant="outline" size="sm" class="w-full" @click="router.push('/import/legacy')">
                {{ t('help.backup.importV1') }}<ArrowRight />
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>
    </SectionNav>
  </div>
</template>
