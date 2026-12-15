<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AppLogo from '@/components/AppLogo.vue'
import LanguageSwitcher from '@/components/LanguageSwitcher.vue'
import { ChevronsUpDown, CircleArrowUp, CircleHelp, KeyRound, LogOut, Monitor, Moon, Rocket, Search, Sun } from '@lucide/vue'
import { systemApi } from '@/api'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarRail,
  SidebarTrigger,
} from '@/components/ui/sidebar'
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
} from '@/components/ui/breadcrumb'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { Separator } from '@/components/ui/separator'
import ChangePasswordDialog from '@/components/ChangePasswordDialog.vue'
import { confirm } from '@/composables/useConfirm'
import { useAuthStore } from '@/stores/auth'
import { useThemeStore, type ThemeMode } from '@/stores/theme'
import { useUpdateStore } from '@/stores/update'
import CommandPalette from './CommandPalette.vue'
import SidebarAutoClose from './SidebarAutoClose.vue'
import { NAV, NAV_GROUPS } from './nav'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const theme = useThemeStore()
const { t } = useI18n()

const pwdOpen = ref(false)
const cmdOpen = ref(false)
const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)

const activeMenu = computed(() => route.meta.menu || route.path)
const current = computed(() => NAV.find((n) => n.path === activeMenu.value))
const isSubPage = computed(() => !!current.value && route.path !== current.value.path)

const themeMode = computed({
  get: () => theme.mode,
  set: (v: string) => theme.setMode(v as ThemeMode),
})

const version = ref('')
const update = useUpdateStore()

onMounted(() => {
  auth.fetchMe().catch(() => {})
  systemApi
    .info()
    .then((i) => (version.value = i.version))
    .catch(() => {})
  update.load().catch(() => {})
})

async function logout() {
  const ok = await confirm({ title: t('layout.logout'), description: t('layout.logoutConfirm'), confirmText: t('layout.logoutAction') })
  if (!ok) return
  auth.reset()
  router.replace({ name: 'login' })
}
</script>

<template>
  <SidebarProvider>
    <Sidebar collapsible="icon" variant="sidebar">
      <SidebarHeader>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton size="lg" as-child>
              <router-link to="/">
                <div class="flex size-8 shrink-0 items-center justify-center">
                  <AppLogo class="size-8" />
                </div>
                <div class="grid grid-cols-1 flex-1 text-left leading-tight">
                  <span class="truncate font-semibold">cfst-ddns</span>
                  <span class="text-muted-foreground truncate text-xs">{{ t('layout.tagline') }}</span>
                </div>
              </router-link>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>

      <SidebarContent>
        <SidebarGroup v-for="g in NAV_GROUPS" :key="g.key">
          <SidebarGroupLabel>{{ t(g.label) }}</SidebarGroupLabel>
          <SidebarGroupContent>
            <SidebarMenu>
              <SidebarMenuItem v-for="n in NAV.filter((x) => x.group === g.key)" :key="n.path">
                <SidebarMenuButton as-child :is-active="activeMenu === n.path" :tooltip="t(n.title)">
                  <router-link :to="n.path">
                    <component :is="n.icon" />
                    <span>{{ t(n.title) }}</span>
                  </router-link>
                </SidebarMenuButton>
              </SidebarMenuItem>
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      </SidebarContent>

      <SidebarFooter>
        <SidebarMenu>
          <SidebarMenuItem>
            <DropdownMenu>
              <DropdownMenuTrigger as-child>
                <SidebarMenuButton size="lg" class="data-[state=open]:bg-sidebar-accent">
                  <div class="relative shrink-0">
                    <Avatar class="size-8 rounded-lg">
                      <AvatarFallback class="bg-primary/15 text-primary rounded-lg font-semibold">
                        {{ (auth.username || 'A').slice(0, 1).toUpperCase() }}
                      </AvatarFallback>
                    </Avatar>
                    <span
                      v-if="update.available"
                      class="bg-primary ring-sidebar absolute -top-0.5 -right-0.5 size-2.5 rounded-full ring-2"
                      :title="t('layout.updateAvailable', { version: update.info?.latest })"
                    />
                  </div>
                  <div class="grid grid-cols-1 flex-1 text-left text-sm leading-tight">
                    <span class="truncate font-medium">{{ auth.username || t('layout.admin') }}</span>
                    <span class="text-muted-foreground truncate text-xs">{{ t('layout.admin') }}</span>
                  </div>
                  <ChevronsUpDown class="ml-auto size-4" />
                </SidebarMenuButton>
              </DropdownMenuTrigger>
              <DropdownMenuContent side="top" align="start" class="w-(--reka-dropdown-menu-trigger-width) min-w-56">
                <DropdownMenuLabel class="flex items-center gap-2 py-1.5 font-normal">
                  <Avatar class="size-8 rounded-lg">
                    <AvatarFallback class="bg-primary/15 text-primary rounded-lg font-semibold">
                      {{ (auth.username || 'A').slice(0, 1).toUpperCase() }}
                    </AvatarFallback>
                  </Avatar>
                  <div class="grid grid-cols-1 min-w-0 flex-1 leading-tight">
                    <span class="truncate text-sm font-medium">{{ auth.username || t('layout.admin') }}</span>
                    <span class="text-muted-foreground truncate text-xs">cfst-ddns {{ version || '' }}</span>
                  </div>
                </DropdownMenuLabel>
                <DropdownMenuSeparator />
                <template v-if="update.available">
                  <DropdownMenuItem class="text-primary focus:text-primary" @select="router.push({ path: '/settings', hash: '#system' })">
                    <CircleArrowUp class="text-primary" /><span class="truncate">{{ t('layout.updateAvailable', { version: update.info?.latest }) }}</span>
                  </DropdownMenuItem>
                  <DropdownMenuSeparator />
                </template>
                <DropdownMenuItem @select="pwdOpen = true"><KeyRound />{{ t('layout.changePassword') }}</DropdownMenuItem>
                <DropdownMenuItem @select="router.push('/welcome')"><Rocket />{{ t('layout.quickStartWizard') }}</DropdownMenuItem>
                <DropdownMenuSub>
                  <DropdownMenuSubTrigger class="gap-2">
                    <Sun v-if="theme.mode === 'light'" class="text-muted-foreground size-4" />
                    <Moon v-else-if="theme.mode === 'dark'" class="text-muted-foreground size-4" />
                    <Monitor v-else class="text-muted-foreground size-4" />
                    {{ t('layout.theme') }}
                  </DropdownMenuSubTrigger>
                  <DropdownMenuSubContent>
                    <DropdownMenuRadioGroup v-model="themeMode">
                      <DropdownMenuRadioItem value="light">{{ t('layout.themeLight') }}</DropdownMenuRadioItem>
                      <DropdownMenuRadioItem value="dark">{{ t('layout.themeDark') }}</DropdownMenuRadioItem>
                      <DropdownMenuRadioItem value="system">{{ t('layout.themeSystem') }}</DropdownMenuRadioItem>
                    </DropdownMenuRadioGroup>
                  </DropdownMenuSubContent>
                </DropdownMenuSub>
                <DropdownMenuSeparator />
                <DropdownMenuItem variant="destructive" @select="logout"><LogOut />{{ t('layout.logout') }}</DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>

    <SidebarInset class="min-w-0">
      <header
        class="bg-background/80 sticky top-0 z-20 flex h-14 shrink-0 items-center gap-1.5 border-b px-3 backdrop-blur sm:gap-2 md:px-4"
      >
        <SidebarTrigger class="-ml-1 shrink-0" />
        <Separator orientation="vertical" class="mr-0.5 shrink-0 data-[orientation=vertical]:h-4 sm:mr-1" />
        <Breadcrumb class="min-w-0 flex-1 overflow-hidden">
          <BreadcrumbList class="flex-nowrap">
            <BreadcrumbItem class="hidden shrink-0 sm:inline-flex">
              <BreadcrumbLink as-child><router-link to="/">cfst-ddns</router-link></BreadcrumbLink>
            </BreadcrumbItem>
            <BreadcrumbSeparator class="hidden shrink-0 sm:block" />
            <template v-if="isSubPage && current">
              <BreadcrumbItem class="hidden shrink-0 sm:inline-flex">
                <BreadcrumbLink as-child><router-link :to="current.path">{{ t(current.title) }}</router-link></BreadcrumbLink>
              </BreadcrumbItem>
              <BreadcrumbSeparator class="hidden shrink-0 sm:block" />
            </template>
            <BreadcrumbItem class="min-w-0">
              <BreadcrumbPage class="truncate">{{ route.meta.title ? t(route.meta.title) : '' }}</BreadcrumbPage>
            </BreadcrumbItem>
          </BreadcrumbList>
        </Breadcrumb>
        <div class="ml-auto flex shrink-0 items-center gap-0.5 sm:gap-1.5">
          <Button
            variant="outline"
            size="sm"
            class="text-muted-foreground hidden h-8 w-44 justify-start gap-2 font-normal md:flex lg:w-56"
            @click="cmdOpen = true"
          >
            <Search class="size-4" />
            <span class="min-w-0 truncate">{{ t('layout.searchPlaceholder') }}</span>
            <kbd class="bg-muted ml-auto shrink-0 rounded border px-1.5 font-mono text-xs">{{ isMac ? '⌘' : 'Ctrl' }} K</kbd>
          </Button>
          <Button
            variant="ghost"
            size="icon"
            class="size-8 md:hidden"
            :aria-label="t('layout.palette.title')"
            :title="t('layout.palette.title')"
            @click="cmdOpen = true"
          >
            <Search />
          </Button>
          <Button variant="ghost" size="icon" class="size-8" as-child>
            <router-link to="/help" :aria-label="t('common.help')" :title="t('common.help')"><CircleHelp /></router-link>
          </Button>
          <LanguageSwitcher />
          <Button
            variant="ghost"
            size="icon"
            class="size-8"
            :aria-label="theme.dark ? t('layout.switchToLight') : t('layout.switchToDark')"
            :title="theme.dark ? t('layout.switchToLight') : t('layout.switchToDark')"
            @click="theme.toggle()"
          >
            <Sun v-if="theme.dark" />
            <Moon v-else />
          </Button>
          <Button variant="ghost" size="icon" class="size-8" as-child>
            <a href="https://github.com/lonelyman0108/cfst-ddns" target="_blank" rel="noopener" aria-label="GitHub" title="GitHub">
              <svg viewBox="0 0 16 16" class="size-4" fill="currentColor" aria-hidden="true">
                <path
                  d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z"
                />
              </svg>
            </a>
          </Button>
        </div>
      </header>
      <main class="mx-auto w-full min-w-0 max-w-[1400px] flex-1 p-3 sm:p-4 md:p-6">
        <router-view v-slot="{ Component, route: r }">
          <component :is="Component" :key="r.path" />
        </router-view>
      </main>
    </SidebarInset>

    <CommandPalette v-model="cmdOpen" />
    <SidebarAutoClose />
    <ChangePasswordDialog v-model="pwdOpen" />
  </SidebarProvider>
</template>
