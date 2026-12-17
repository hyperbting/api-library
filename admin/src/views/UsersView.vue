<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import Button from 'primevue/button'
import Card from 'primevue/card'
import InputText from 'primevue/inputtext'
import Message from 'primevue/message'
import Tag from 'primevue/tag'
import { useSession } from '../session'

interface Provider { providerId: string; label: string; platformUid: string; displayName?: string }
interface Row {
  uid: string
  providers: Provider[]
  roles: string[]
  createdAt?: string
  lastSignIn?: string
  lastRefresh?: string
}
interface Page { accounts: Row[]; scanned: number; nextPageToken?: string }

const session = useSession()
const rows = ref<Row[]>([])
const scanned = ref(0)
const nextToken = ref('')
const loading = ref(false)
const loaded = ref(false)
const error = ref('')
const search = ref('')
const pageSize = 100
const registeredOnly = ref(false)
const roleFilter = ref('')
const savingRoles = ref<string | null>(null)
const roleError = ref<string | null>(null)

// Sorting is on the rows loaded so far: the server scans in uid order, and the dates come from Firebase Auth,
// so it cannot sort the whole list. "Load all" brings in every page first.
type SortKey = '' | 'createdAt' | 'lastSignIn'
const sortKey = ref<SortKey>('')
const sortDesc = ref(true)
const sortedRows = computed(() => {
  const key = sortKey.value
  if (!key) return rows.value
  const time = (r: Row) => (r[key] ? new Date(r[key] as string).getTime() : NaN)
  return [...rows.value].sort((a, b) => {
    const ta = time(a), tb = time(b)
    if (Number.isNaN(ta) || Number.isNaN(tb)) return Number.isNaN(ta) ? (Number.isNaN(tb) ? 0 : 1) : -1 // no date: last
    return sortDesc.value ? tb - ta : ta - tb
  })
})
function sortBy(key: Exclude<SortKey, ''>) {
  if (sortKey.value !== key) {
    sortKey.value = key
    sortDesc.value = true
  } else if (sortDesc.value) {
    sortDesc.value = false
  } else {
    sortKey.value = '' // third click: back to uid order
  }
}
function sortMark(key: Exclude<SortKey, ''>): string {
  return sortKey.value === key ? (sortDesc.value ? ' ▼' : ' ▲') : ''
}

// One endpoint for both views: GET /admin/users scans the Firestore users collection a page at a time;
// registered=true keeps the players linked to an email or Play Games / Game Center / Apple / Google account,
// role= keeps the users with that role.
async function load(more = false): Promise<boolean> {
  loading.value = true
  error.value = ''
  try {
    const params = new URLSearchParams({ pageSize: String(pageSize) })
    if (more && nextToken.value) params.set('pageToken', nextToken.value)
    if (search.value.trim()) params.set('search', search.value.trim())
    if (registeredOnly.value) params.set('registered', 'true')
    if (roleFilter.value) params.set('role', roleFilter.value)
    const res = await session.api(`/admin/users?${params.toString()}`)
    const body = (await res.json()) as Page & { error?: string }
    if (!res.ok) throw new Error(body.error ?? `The server answered ${res.status}.`)
    rows.value = more ? rows.value.concat(body.accounts) : body.accounts
    scanned.value = (more ? scanned.value : 0) + body.scanned
    nextToken.value = body.nextPageToken ?? ''
    loaded.value = true
    return true
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Could not reach the server.'
    return false
  } finally {
    loading.value = false
  }
}

const loadingAll = ref(false)
async function loadAll() {
  loadingAll.value = true
  try {
    while (nextToken.value && (await load(true))) { /* next page */ }
  } finally {
    loadingAll.value = false
  }
}

function clearSearch() {
  search.value = ''
  load()
}

function when(iso?: string): string {
  if (!iso) return ''
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleString()
}

async function copy(text: string) {
  try { await navigator.clipboard.writeText(text) } catch { /* the uid is selectable anyway */ }
}

async function updateRoles(row: Row, newRoles: string[]) {
  roleError.value = null
  savingRoles.value = row.uid
  try {
    const res = await session.api(`/admin/users/${encodeURIComponent(row.uid)}`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ roles: newRoles }),
    })
    const body = (await res.json()) as { roles?: string[]; error?: string }
    if (!res.ok) throw new Error(body.error ?? `The server answered ${res.status}.`)
    row.roles = body.roles ?? newRoles
  } catch (e) {
    roleError.value = e instanceof Error ? e.message : 'Failed to update roles.'
  } finally {
    savingRoles.value = null
  }
}

function toggleRole(row: Row, role: string) {
  if (savingRoles.value) return
  const current = row.roles ?? []
  const next = current.includes(role) ? current.filter((r) => r !== role) : [...current, role]
  updateRoles(row, next)
}

const AVAILABLE_ROLES = ['admin', 'developer', 'moderator', 'worker', 'player', 'guest']

watch([registeredOnly, roleFilter], () => load())
onMounted(() => load())
</script>

<template>
  <main class="wrap">
    <Card>
      <template #title>{{ registeredOnly ? 'Registered players' : 'All users' }}</template>
      <template #subtitle>
        {{ registeredOnly
          ? 'Players linked to an email account (listed first) or to Play Games / Game Center / Apple / Google. Guests are left out, so a page can show few rows.'
          : 'Every document of the Firestore users collection, guests included. Toggle roles with the tags; changes save at once.' }}
      </template>
      <template #content>
        <Message v-if="error" severity="error" :closable="false">{{ error }}</Message>
        <Message v-if="roleError" severity="error" :closable="false">{{ roleError }}</Message>

        <form class="bar" @submit.prevent="load()">
          <InputText v-model="search" placeholder="Exact uid (or e|email)" style="max-width: 280px" :disabled="loading" />
          <Button type="submit" label="Search" icon="pi pi-search" size="small" :loading="loading" />
          <Button v-if="search" type="button" label="Clear" severity="secondary" size="small" :disabled="loading" @click="clearSearch" />
          <label class="filter-label"><input v-model="registeredOnly" type="checkbox" :disabled="loading" /> Registered players only</label>
          <label class="filter-label">
            Role
            <select v-model="roleFilter" :disabled="loading">
              <option value="">any</option>
              <option v-for="role in AVAILABLE_ROLES" :key="role" :value="role">{{ role }}</option>
            </select>
          </label>
          <Button type="button" label="Refresh" icon="pi pi-refresh" severity="secondary" size="small" :loading="loading" @click="load()" />
        </form>
        <p v-if="loaded" class="sub">
          {{ rows.length }} {{ registeredOnly ? 'players' : 'users' }} shown, {{ scanned }} users scanned<template v-if="nextToken">, more to load</template>
        </p>

        <p v-if="loaded && !rows.length" class="empty">No {{ registeredOnly ? 'players' : 'users' }} {{ nextToken ? 'on this page yet' : 'found' }}.</p>
        <div v-if="rows.length" class="scroll">
          <table class="rows">
            <thead>
              <tr>
                <th>Player (uid)</th>
                <th>Linked to</th>
                <th>Name</th>
                <th><button type="button" class="sort" @click="sortBy('createdAt')">Created{{ sortMark('createdAt') }}</button></th>
                <th><button type="button" class="sort" @click="sortBy('lastSignIn')">Last sign-in{{ sortMark('lastSignIn') }}</button></th>
                <th>Roles</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="r in sortedRows" :key="r.uid">
                <td class="uid">
                  {{ r.uid }}
                  <Button icon="pi pi-copy" size="small" text severity="secondary" aria-label="Copy uid" @click="copy(r.uid)" />
                </td>
                <td>
                  <template v-if="r.providers.length">
                    <Tag v-for="p in r.providers" :key="p.providerId" :title="p.platformUid" class="gap" severity="info" :value="p.label" />
                  </template>
                  <span v-else class="sub">guest</span>
                </td>
                <td>{{ r.providers.map((p) => p.displayName).filter(Boolean).join(', ') || '—' }}</td>
                <td class="sub">{{ when(r.createdAt) }}</td>
                <td class="sub">{{ when(r.lastSignIn) }}</td>
                <td class="roles-cell">
                  <Tag
                    v-for="role in AVAILABLE_ROLES"
                    :key="role"
                    :severity="r.roles.includes(role) ? 'success' : 'secondary'"
                    :value="role"
                    class="role-tag"
                    :style="{ opacity: savingRoles === r.uid ? 0.5 : r.roles.includes(role) ? 1 : 0.6 }"
                    @click="toggleRole(r, role)"
                  />
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div v-if="nextToken" class="more">
          <Button label="Load more" icon="pi pi-angle-down" severity="secondary" :loading="loading && !loadingAll" :disabled="loadingAll" @click="load(true)" />
          <Button label="Load all" icon="pi pi-angle-double-down" severity="secondary" :loading="loadingAll" :disabled="loading && !loadingAll" @click="loadAll" />
        </div>
        <p v-if="sortKey && nextToken" class="sub center">Sorted among the rows loaded so far: load all to sort everyone.</p>
      </template>
      <template #footer>
        <router-link :to="{ name: 'home' }">Back</router-link>
      </template>
    </Card>
  </main>
</template>

<style scoped>
.wrap { max-width: 1440px; margin: 0 auto; padding: 16px; }
.bar { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin: 12px 0; }
.filter-label { display: inline-flex; gap: 4px; align-items: center; }
.empty { opacity: 0.7; }
.scroll { overflow-x: auto; }
.rows { width: 100%; border-collapse: collapse; }
.rows th, .rows td { text-align: left; padding: 8px; border-bottom: 1px solid var(--p-content-border-color, #ddd); vertical-align: top; }
/* A Firebase uid is 28 characters: keep it on one line, copy button beside it; long e|email ids still fit. */
.uid { font-family: ui-monospace, monospace; font-size: 0.85rem; white-space: nowrap; min-width: 24rem; }
.sort { background: none; border: 0; padding: 0; font: inherit; font-weight: inherit; color: inherit; cursor: pointer; white-space: nowrap; }
.sort:hover { text-decoration: underline; }
.center { text-align: center; }
.sub { font-size: 0.85rem; opacity: 0.75; }
.gap { margin-right: 4px; }
.roles-cell { display: flex; flex-wrap: wrap; gap: 4px; }
.role-tag { cursor: pointer; transition: opacity 0.1s; }
.more { display: flex; justify-content: center; gap: 8px; margin-top: 12px; }
</style>
