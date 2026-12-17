<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import Button from 'primevue/button'
import Card from 'primevue/card'
import Checkbox from 'primevue/checkbox'
import InputText from 'primevue/inputtext'
import Message from 'primevue/message'
import Paginator from 'primevue/paginator'
import Tag from 'primevue/tag'
import { useSession } from '../session'

interface Provider { providerId: string; label: string; platformUid: string; displayName?: string }
interface Row {
  uid: string
  providers: Provider[]
  createdAt?: string
  lastSignIn?: string
  lastRefresh?: string
  roles?: string[]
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
const pageSize = ref(50)
const showPlayersOnly = ref(false);
watch(showPlayersOnly, (newVal) => {
  console.log('showPlayersOnly changed to:', newVal);
});
const savingRoles = ref<string | null>(null)
const roleError = ref<string | null>(null)

const endpoint = () => (showPlayersOnly.value ? '/admin/accounts' : '/admin/users')
const title = () => (showPlayersOnly.value ? 'Registered Players' : 'All Users')

async function load(more = false) {
  loading.value = true
  error.value = ''
  try {
    const params = new URLSearchParams()
    if (more && nextToken.value) params.set('pageToken', nextToken.value)
    if (pageSize.value) params.set('pageSize', String(pageSize.value))
    if (search.value.trim()) params.set('search', search.value.trim())
    const query = params.toString() ? `?${params.toString()}` : ''
    const res = await session.api(endpoint() + query)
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
    if (!res.ok) {
      const body = await res.json()
      throw new Error(body.error ?? `The server answered ${res.status}.`)
    }
    row.roles = newRoles
  } catch (e) {
    roleError.value = e instanceof Error ? e.message : 'Failed to update roles.'
  } finally {
    savingRoles.value = null
  }
}

function toggleRole(row: Row, role: string) {
  const current = row.roles ?? []
  const next = current.includes(role) ? current.filter((r) => r !== role) : [...current, role]
  updateRoles(row, next)
}

const AVAILABLE_ROLES = ['admin', 'developer', 'moderator', 'worker', 'player', 'guest']

watch(() => search.value, () => load(), { immediate: false })
watch(showPlayersOnly, () => load())
onMounted(() => load())
</script>

<template>
  <main class="wrap">
    <Card>
      <template #title>{{ title() }}</template>
      <template #subtitle>
        {{ showPlayersOnly ? 'Linked Play Games / Game Center accounts (Firebase Auth).' : 'All users from Firestore. Use search to find a UID. Toggle roles with the tags; changes save immediately.' }}
      </template>
      <template #content>
        <Message v-if="error" severity="error" :closable="false">{{ error }}</Message>
        <Message v-if="roleError" severity="error" :closable="false">{{ roleError }}</Message>

        <div class="bar">
          <InputText
            v-model="search"
            :placeholder="showPlayersOnly ? 'Search player UID' : 'Search by UID'"
            style="max-width: 280px"
            :disabled="loading"
          />
          <label class="filter-label"><input type="checkbox" v-model="showPlayersOnly" :disabled="loading" /> Registered players only</label>
          <Button label="Refresh" icon="pi pi-refresh" severity="secondary" size="small" :loading="loading" @click="load()" />
          <span v-if="loaded" class="sub">{{ rows.length }} {{ showPlayersOnly ? 'players' : 'users' }} ({{ scanned }} scanned)<template v-if="nextToken">, more available</template></span>
        </div>

        <p v-if="loaded && !rows.length" class="empty">No {{ showPlayersOnly ? 'players' : 'users' }} found.</p>
        <div v-if="rows.length" class="scroll">
          <table class="rows">
            <thead>
              <tr>
                <th>Player (uid)</th>
                <th>Linked to</th>
                <th>Name</th>
                <th>Created</th>
                <th>Last sign-in</th>
                <th v-if="!showPlayersOnly">Roles</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="r in rows" :key="r.uid">
                <td class="uid">
                  {{ r.uid }}
                  <Button icon="pi pi-copy" size="small" text severity="secondary" aria-label="Copy uid" @click="copy(r.uid)" />
                </td>
                <td>
                  <Tag v-if="r.providers?.length" v-for="p in r.providers" :key="p.providerId" class="gap" severity="info" :value="p.label" />
                  <span v-else class="sub">—</span>
                </td>
                <td>{{ r.providers?.map((p) => p.displayName).filter(Boolean).join(', ') || '—' }}</td>
                <td class="sub">{{ when(r.createdAt) }}</td>
                <td class="sub">{{ when(r.lastSignIn) }}</td>
                <td v-if="!showPlayersOnly" class="roles-cell">
                  <Tag
                    v-for="role in AVAILABLE_ROLES"
                    :key="role"
                    :severity="r.roles?.includes(role) ? 'success' : 'secondary'"
                    :value="role"
                    @click="toggleRole(r, role)"
                    class="role-tag cursor-pointer"
                    :style="{ opacity: savingRoles === r.uid ? 0.5 : 1 }"
                  />
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <Paginator
          v-if="nextToken"
          :rows="pageSize"
          :totalRecords="scanned + 1"
          :alwaysShow="true"
          @page="() => load()"
        />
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
.empty { opacity: 0.7; }
.scroll { overflow-x: auto; }
.rows { width: 100%; border-collapse: collapse; }
.rows th, .rows td { text-align: left; padding: 8px; border-bottom: 1px solid var(--p-content-border-color, #ddd); vertical-align: top; }
.uid { font-family: ui-monospace, monospace; font-size: 0.85rem; word-break: break-all; }
.sub { font-size: 0.85rem; opacity: 0.75; }
.gap { margin-right: 4px; }
.roles-cell { display: flex; flex-wrap: wrap; gap: 4px; }
.role-tag { cursor: pointer; transition: opacity 0.1s; }
.cursor-pointer { cursor: pointer; }
</style>
