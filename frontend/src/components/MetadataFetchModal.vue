<template>
  <div
    class="fixed inset-0 z-50 flex items-center justify-center p-4 sm:p-6 overflow-y-auto bg-black/80 backdrop-blur-sm animate-fade-in"
    @click.self="$emit('close')"
  >
    <div
      class="relative w-full max-w-3xl bg-[#11131b] border border-white/[0.1] rounded-3xl p-5 sm:p-7 shadow-2xl shadow-black/90 flex flex-col gap-4 max-h-[90vh]"
    >
      <!-- Close Button -->
      <button
        type="button"
        @click="$emit('close')"
        class="absolute top-4 right-4 p-2 rounded-full text-slate-400 hover:text-white hover:bg-white/[0.06] transition-colors cursor-pointer"
        title="Close"
      >
        <X class="w-5 h-5" />
      </button>

      <!-- Header -->
      <div class="flex items-center gap-3 pr-8">
        <div class="w-10 h-10 rounded-xl bg-glacier-400/10 border border-glacier-400/20 flex items-center justify-center text-glacier-400 flex-shrink-0">
          <Globe class="w-5 h-5" />
        </div>
        <div>
          <h2 class="text-base sm:text-lg font-bold text-white tracking-tight">Fetch Book Metadata Online</h2>
          <p class="text-xs text-slate-400">
            Search by Title, Author, ISBN, or paste a <span class="text-glacier-400">Goodreads URL</span> directly
          </p>
        </div>
      </div>

      <!-- Search Form -->
      <form @submit.prevent="runSearch" class="space-y-3">
        <div class="flex flex-col sm:flex-row gap-2">
          <div class="relative flex-1">
            <Search class="w-4 h-4 text-slate-500 absolute left-3.5 top-1/2 -translate-y-1/2 pointer-events-none" />
            <input
              ref="queryInputRef"
              v-model="query"
              type="text"
              placeholder="Title, author, ISBN, or https://www.goodreads.com/book/show/..."
              class="w-full pl-10 pr-9 py-2.5 rounded-xl bg-slate-900/90 border border-white/[0.1] text-white text-xs placeholder-slate-500 focus:outline-none focus:border-glacier-400 focus:ring-1 focus:ring-glacier-400 transition-colors"
            />
            <button
              v-if="query"
              type="button"
              @click="query = ''"
              class="absolute right-2.5 top-1/2 -translate-y-1/2 p-1 rounded text-slate-500 hover:text-slate-300 cursor-pointer"
            >
              <X class="w-3.5 h-3.5" />
            </button>
          </div>
          <button
            type="submit"
            :disabled="searching || !query.trim()"
            class="flex items-center justify-center gap-2 px-5 py-2.5 rounded-xl bg-glacier-500 hover:bg-glacier-400 text-slate-950 text-xs font-bold shadow-md shadow-glacier-500/20 transition-all cursor-pointer disabled:opacity-50"
          >
            <Loader2 v-if="searching" class="w-4 h-4 animate-spin" />
            <Search v-else class="w-4 h-4" />
            <span>{{ searching ? 'Searching...' : 'Search' }}</span>
          </button>
        </div>

        <!-- Source Filter & Cover Toggle Row -->
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex flex-wrap items-center gap-1.5">
            <button
              v-for="src in sources"
              :key="src.id"
              type="button"
              @click="selectSource(src.id)"
              class="px-3 py-1 rounded-lg text-[11px] font-medium border transition-all cursor-pointer"
              :class="selectedSource === src.id
                ? 'bg-glacier-500/20 text-glacier-300 border-glacier-400/40'
                : 'bg-white/[0.03] text-slate-400 border-white/[0.08] hover:text-slate-200 hover:bg-white/[0.06]'"
            >
              {{ src.label }}
            </button>
          </div>

          <label class="inline-flex items-center gap-2 text-xs text-slate-300 cursor-pointer select-none">
            <input
              v-model="applyCover"
              type="checkbox"
              class="rounded border-white/20 bg-slate-900 text-glacier-500 focus:ring-glacier-400"
            />
            <span>Download & apply cover image</span>
          </label>
        </div>
      </form>

      <!-- Provider Warnings (non-fatal) -->
      <div
        v-if="warnings.length > 0"
        class="p-2.5 rounded-xl bg-amber-500/10 border border-amber-500/20 text-[11px] text-amber-300/90 flex items-start gap-2"
      >
        <AlertCircle class="w-4 h-4 flex-shrink-0 mt-0.5 text-amber-400" />
        <div class="space-y-0.5 min-w-0">
          <p class="font-medium text-amber-200" v-if="results.length > 0">Some providers had issues (showing available results):</p>
          <p v-for="(w, idx) in warnings" :key="idx" class="break-words">{{ w }}</p>
        </div>
      </div>

      <!-- Error State -->
      <div
        v-if="errorMsg"
        class="p-3 rounded-xl bg-rose-500/10 border border-rose-500/20 text-xs text-rose-300"
      >
        {{ errorMsg }}
      </div>

      <!-- Results List -->
      <div class="flex-1 overflow-y-auto space-y-3 pr-1 min-h-[240px]">
        <!-- Loading Skeleton -->
        <div v-if="searching" class="py-16 flex flex-col items-center justify-center text-slate-400">
          <Loader2 class="w-7 h-7 text-glacier-400 animate-spin mb-2" />
          <p class="text-xs">Querying online book catalogs...</p>
        </div>

        <!-- Empty State -->
        <div
          v-else-if="hasSearched && results.length === 0 && !errorMsg"
          class="py-14 flex flex-col items-center justify-center text-center px-4"
        >
          <BookOpen class="w-8 h-8 text-slate-600 mb-2" />
          <p class="text-sm font-semibold text-slate-300">No matching books found</p>
          <p class="text-xs text-slate-500 mt-1 max-w-md">
            Try shortening the title, searching with ISBN, or pasting a direct Goodreads book URL.
          </p>
        </div>

        <!-- Candidate Cards -->
        <div
          v-for="(item, idx) in results"
          :key="`${item.source}-${item.source_id}-${idx}`"
          class="flex gap-4 p-3.5 rounded-2xl bg-[#0b0d14] border border-white/[0.08] hover:border-glacier-400/30 transition-all"
        >
          <!-- Cover Preview -->
          <div class="w-16 sm:w-20 aspect-[2/3] rounded-xl overflow-hidden bg-slate-900 border border-white/[0.08] flex-shrink-0 flex items-center justify-center">
            <img
              v-if="item.cover_url && !failedCovers[idx]"
              :src="item.cover_url"
              :alt="item.title"
              class="w-full h-full object-cover"
              referrerpolicy="no-referrer"
              @error="failedCovers[idx] = true"
            />
            <BookOpen v-else class="w-6 h-6 text-slate-600" />
          </div>

          <!-- Metadata Details -->
          <div class="flex-1 min-w-0 flex flex-col justify-between gap-2">
            <div>
              <div class="flex flex-wrap items-center gap-1.5 mb-1">
                <span
                  class="px-2 py-0.5 rounded-md text-[10px] font-bold uppercase tracking-wider border"
                  :class="sourceBadgeClass(item.source)"
                >
                  {{ item.source_label || item.source }}
                </span>
                <span v-if="item.pub_date" class="text-[11px] text-slate-400 font-mono">
                  {{ item.pub_date }}
                </span>
                <span v-if="item.language" class="text-[10px] px-1.5 py-0.5 rounded bg-white/[0.05] text-slate-400 uppercase font-mono">
                  {{ item.language }}
                </span>
                <span v-if="item.isbn" class="text-[10px] text-slate-500 font-mono">
                  ISBN: {{ item.isbn }}
                </span>
              </div>

              <h3 class="text-sm font-bold text-white leading-snug line-clamp-2">
                {{ item.title }}
              </h3>
              <p class="text-xs text-glacier-400 mt-0.5 truncate">
                {{ (item.authors && item.authors.length > 0) ? item.authors.join(', ') : 'Unknown Author' }}
                <span v-if="item.publisher" class="text-slate-500"> • {{ item.publisher }}</span>
              </p>

              <p v-if="item.series" class="text-[11px] text-amber-300/90 mt-1">
                Series: {{ item.series }}<span v-if="item.series_index"> #{{ item.series_index }}</span>
              </p>

              <p v-if="item.description" class="text-[11px] text-slate-400 mt-1.5 line-clamp-2 leading-relaxed">
                {{ item.description }}
              </p>

              <div v-if="item.tags && item.tags.length > 0" class="flex flex-wrap gap-1 mt-2">
                <span
                  v-for="(tag, tIdx) in item.tags.slice(0, 4)"
                  :key="tIdx"
                  class="px-2 py-0.5 rounded-md bg-white/[0.04] border border-white/[0.06] text-[10px] text-slate-400"
                >
                  #{{ tag }}
                </span>
              </div>
            </div>

            <div class="flex items-center justify-between gap-2 pt-1">
              <a
                v-if="item.source_url"
                :href="item.source_url"
                target="_blank"
                rel="noopener noreferrer"
                class="inline-flex items-center gap-1 text-[11px] text-slate-500 hover:text-glacier-400 transition-colors"
              >
                <ExternalLink class="w-3 h-3" />
                <span>View source</span>
              </a>
              <span v-else></span>

              <button
                type="button"
                :disabled="applyingIdx !== null"
                @click="handleApply(item, idx)"
                class="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-xl bg-glacier-500/15 hover:bg-glacier-500 text-glacier-300 hover:text-slate-950 border border-glacier-400/30 hover:border-glacier-400 text-xs font-semibold transition-all cursor-pointer disabled:opacity-50"
              >
                <Loader2 v-if="applyingIdx === idx" class="w-3.5 h-3.5 animate-spin" />
                <Check v-else class="w-3.5 h-3.5" />
                <span>{{ applyingIdx === idx ? 'Fetching Details...' : 'Apply Metadata' }}</span>
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, reactive, onMounted, nextTick } from 'vue'
import { Globe, Search, X, Loader2, BookOpen, AlertCircle, Check, ExternalLink } from 'lucide-vue-next'
import { searchOnlineMetadata } from '../api/client'

const props = defineProps({
  initialQuery: {
    type: String,
    default: ''
  }
})

const emit = defineEmits(['close', 'select'])

const sources = [
  { id: 'all', label: 'All Sources' },
  { id: 'goodreads', label: 'Goodreads' },
  { id: 'google_books', label: 'Google Books' },
  { id: 'open_library', label: 'Open Library' }
]

const queryInputRef = ref(null)
const query = ref(props.initialQuery || '')
const selectedSource = ref('all')
const applyCover = ref(true)
const searching = ref(false)
const applyingIdx = ref(null)
const hasSearched = ref(false)
const errorMsg = ref('')
const results = ref([])
const warnings = ref([])
const failedCovers = reactive({})

function sourceBadgeClass(source) {
  switch (source) {
    case 'google_books':
      return 'bg-sky-500/10 text-sky-300 border-sky-500/20'
    case 'open_library':
      return 'bg-emerald-500/10 text-emerald-300 border-emerald-500/20'
    case 'goodreads':
      return 'bg-amber-500/10 text-amber-300 border-amber-500/20'
    default:
      return 'bg-white/[0.06] text-slate-300 border-white/[0.1]'
  }
}

function selectSource(srcId) {
  selectedSource.value = srcId
  if (query.value.trim()) {
    runSearch()
  }
}

async function runSearch() {
  const q = query.value.trim()
  if (!q || searching.value) return

  searching.value = true
  hasSearched.value = true
  errorMsg.value = ''
  warnings.value = []
  results.value = []
  Object.keys(failedCovers).forEach(k => delete failedCovers[k])

  try {
    const res = await searchOnlineMetadata(q, selectedSource.value)
    results.value = res.items || []
    warnings.value = res.warnings || []
  } catch (err) {
    errorMsg.value = err.message || 'Failed to search metadata'
  } finally {
    searching.value = false
  }
}

async function handleApply(item, idx) {
  if (applyingIdx.value !== null) return

  // Goodreads autocomplete results only carry title/author/cover; fetch full page details before applying
  if (item.source === 'goodreads' && item.source_url && !item.description) {
    applyingIdx.value = idx
    try {
      const detailRes = await searchOnlineMetadata(item.source_url, 'goodreads')
      const full = detailRes?.items?.[0]
      if (full) {
        emit('select', {
          candidate: {
            ...item,
            ...full,
            authors: (full.authors && full.authors.length > 0) ? full.authors : item.authors,
            cover_url: full.cover_url || item.cover_url
          },
          applyCover: applyCover.value
        })
        return
      }
    } catch (err) {
      console.warn('Could not enrich Goodreads details, applying basic metadata:', err)
    } finally {
      applyingIdx.value = null
    }
  }

  emit('select', { candidate: item, applyCover: applyCover.value })
}

onMounted(() => {
  nextTick(() => {
    if (queryInputRef.value) {
      queryInputRef.value.focus()
    }
  })
  if (query.value.trim()) {
    runSearch()
  }
})
</script>
