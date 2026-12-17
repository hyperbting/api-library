<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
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
const savingRoles = ref<string | null>(null)
const roleError = ref<string | null>(null)

// One endpoint for both views: GET /admin/users scans the Firestore users collection a page at a time;
// registered=true keeps the players linked to an email or Play Games / Game Center / Apple / Google account.
async function load(more = false) {
  loading.value = true
  error.value = ''
  try {
    const params = new URLSearchParams({ pageSize: String(pageSize) })
    if (more && nextToken.value) params.set('pageToken', nextToken.value)
    if (search.value.trim()) params.set('search', search.value.trim())
    if (registeredOnly.value) params.set('registered', 'true')
    const res = await session.api(`/admin/users?${params.toString()}`)
    const body = (await res.json()) as Page & { error?: string }
    if (!res.ok) throw new Error(body.error ?? `The server answered ${res.status}.`)
    rows.value = more ? rows.value.concat(body.accounts) : body.accounts
    scanned.value = (more ? scanned.value : 0) + body.scanned
    nextToken.value = body.nextPageToken ?? ''
    loaded.value = true
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Could not reach the server.'
  } finally {
    loading.value = false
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

watch(registeredOnly, () => load())
onMounted(() => load())
</script>

<template>
  <main class="wrap">
    <Card>
      <template #title>{{ registeredOnly ? 'Registered players' : 'All users' }}</template>
      <template #subtitle>
        {{ registeredOnly
          ? 'Players linked to an email account or to Play Games / Game Center / Apple / Google. Guests are left out, so a page can show few rows.'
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
                <th>Created</th>
                <th>Last sign-in</th>
                <th>Roles</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="r in rows" :key="r.uid">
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
          <Button label="Load more" icon="pi pi-angle-down" severity="secondary" :loading="loading" @click="load(true)" />
        </div>
      </template>
      <template #footer>
        <router-link :to="{ name: 'home' }">Back</router-link>
      </template>
    </Card>
  </main>
</template>

<style scoped>
.wrap { max-width: 1100px; margin: 0 auto; padding: 16px; }
.bar { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin: 12px 0; }
.filter-label { display: inline-flex; gap: 4px; align-items: center; }
.empty { opacity: 0.7; }
.scroll { overflow-x: auto; }
.rows { width: 100%; border-collapse: collapse; }
.rows th, .rows td { text-align: left; padding: 8px; border-bottom: 1px solid var(--p-content-border-color, #ddd); vertical-align: top; }
.uid { font-family: ui-monospace, monospace; font-size: 0.85rem; word-break: break-all; }
.sub { font-size: 0.85rem; opacity: 0.75; }
.gap { margin-right: 4px; }
.roles-cell { display: flex; flex-wrap: wrap; gap: 4px; }
.role-tag { cursor: pointer; transition: opacity 0.1s; }
.more { display: flex; justify-content: center; margin-top: 12px; }
</style>
