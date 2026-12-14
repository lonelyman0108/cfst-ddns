<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  ALL_NOTIFY_EVENTS,
  DEFAULT_NOTIFIER_EVENTS,
  ESSENTIAL_NOTIFIER_EVENTS,
  TASK_NOTIFY_EVENTS,
  type NotifyEvent,
} from '@/api/types'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'

type DotTone = 'success' | 'neutral' | 'warning' | 'danger' | 'info'

interface EventGroup {
  key: 'run' | 'health' | 'system'
  events: { id: NotifyEvent; tone: DotTone }[]
}

const props = withDefaults(
  defineProps<{
    modelValue: NotifyEvent[]
    includeSystem?: boolean
  }>(),
  { includeSystem: false },
)

const emit = defineEmits<{
  'update:modelValue': [value: NotifyEvent[]]
}>()

const { t } = useI18n()

const dotClass: Record<DotTone, string> = {
  success: 'bg-success',
  neutral: 'bg-muted-foreground/50',
  warning: 'bg-warning',
  danger: 'bg-destructive',
  info: 'bg-primary',
}

const groups = computed<EventGroup[]>(() => {
  const list: EventGroup[] = [
    {
      key: 'run',
      events: [
        { id: 'dns_updated', tone: 'success' },
        { id: 'ip_unchanged', tone: 'neutral' },
        { id: 'partial_failed', tone: 'warning' },
        { id: 'no_qualified_ip', tone: 'warning' },
        { id: 'verify_failed', tone: 'warning' },
        { id: 'proxy_detected', tone: 'warning' },
        { id: 'run_failed', tone: 'danger' },
      ],
    },
    {
      key: 'health',
      events: [
        { id: 'health_triggered', tone: 'warning' },
        { id: 'health_recovered', tone: 'success' },
      ],
    },
  ]
  if (props.includeSystem) {
    list.push({
      key: 'system',
      events: [{ id: 'update_available', tone: 'info' }],
    })
  }
  return list
})

const allowedOrder = computed<NotifyEvent[]>(() => (props.includeSystem ? ALL_NOTIFY_EVENTS : TASK_NOTIFY_EVENTS))

const selectedSet = computed(() => new Set<NotifyEvent>(props.modelValue ?? []))

function emitOrdered(next: Set<NotifyEvent>) {
  const ordered = allowedOrder.value.filter((ev) => next.has(ev))
  emit('update:modelValue', ordered)
}

function toggle(id: NotifyEvent, checked: boolean) {
  const next = new Set(selectedSet.value)
  if (checked) next.add(id)
  else next.delete(id)
  emitOrdered(next)
}

function groupAllSelected(group: EventGroup) {
  return group.events.every((e) => selectedSet.value.has(e.id))
}

function toggleGroup(group: EventGroup) {
  const next = new Set(selectedSet.value)
  const all = groupAllSelected(group)
  for (const e of group.events) {
    if (all) next.delete(e.id)
    else next.add(e.id)
  }
  emitOrdered(next)
}

const presets = computed(() => {
  const filterAllowed = (evs: NotifyEvent[]) => evs.filter((ev) => allowedOrder.value.includes(ev))
  return [
    { key: 'recommended', events: filterAllowed(DEFAULT_NOTIFIER_EVENTS) },
    { key: 'essential', events: filterAllowed(ESSENTIAL_NOTIFIER_EVENTS) },
    { key: 'all', events: [...allowedOrder.value] },
    { key: 'none', events: [] as NotifyEvent[] },
  ]
})

function matchesPreset(events: NotifyEvent[]) {
  if (events.length !== selectedSet.value.size) return false
  return events.every((ev) => selectedSet.value.has(ev))
}

function applyPreset(events: NotifyEvent[]) {
  emitOrdered(new Set(events))
}
</script>

<template>
  <div class="grid grid-cols-1 gap-3">
    <div class="flex flex-wrap items-center gap-1.5">
      <span class="text-muted-foreground mr-1 text-xs">{{ t('notifiers.presets.label') }}</span>
      <Button
        v-for="p in presets"
        :key="p.key"
        type="button"
        size="sm"
        :variant="matchesPreset(p.events) ? 'secondary' : 'outline'"
        class="h-7 px-2.5 text-xs"
        @click="applyPreset(p.events)"
      >
        {{ t(`notifiers.presets.${p.key}`) }}
      </Button>
    </div>

    <div v-for="group in groups" :key="group.key" class="overflow-hidden rounded-lg border">
      <div class="bg-muted/35 flex items-center justify-between gap-2 border-b px-3 py-2">
        <span class="text-xs font-medium">{{ t(`notifiers.eventGroups.${group.key}`) }}</span>
        <button
          type="button"
          class="text-muted-foreground hover:text-foreground text-xs transition-colors"
          @click="toggleGroup(group)"
        >
          {{ groupAllSelected(group) ? t('notifiers.unselectGroup') : t('notifiers.selectGroup') }}
        </button>
      </div>
      <div class="grid grid-cols-1 gap-2 p-2.5 sm:grid-cols-2">
        <label
          v-for="item in group.events"
          :key="item.id"
          class="hover:bg-accent/40 flex min-w-0 cursor-pointer items-start gap-2.5 rounded-md border px-2.5 py-2 transition-colors"
          :class="selectedSet.has(item.id) ? 'border-primary/40 bg-primary/[0.03]' : 'border-transparent bg-muted/20'"
        >
          <Checkbox
            class="mt-0.5 shrink-0"
            :model-value="selectedSet.has(item.id)"
            @update:model-value="toggle(item.id, !!$event)"
          />
          <div class="min-w-0 flex-1">
            <div class="flex items-center gap-1.5">
              <span class="size-1.5 shrink-0 rounded-full" :class="dotClass[item.tone]" />
              <span class="text-sm font-medium leading-snug">{{ t(`notifiers.eventMeta.${item.id}.label`) }}</span>
            </div>
            <p class="text-muted-foreground mt-0.5 text-xs leading-relaxed">
              {{ t(`notifiers.eventMeta.${item.id}.desc`) }}
            </p>
          </div>
        </label>
      </div>
    </div>
  </div>
</template>
