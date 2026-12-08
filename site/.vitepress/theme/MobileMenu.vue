<script setup lang="ts">
// Every page of the sidebar, in the menu that the button at the top right
// opens on a phone. style.css hides that menu's own three links and the
// sidebar's separate "Menu" button there, so a phone has one menu.
import { computed } from "vue";
import { useData, useRoute, withBase } from "vitepress";

type Item = { text: string; link?: string; items?: Item[] };

const { theme } = useData();
const route = useRoute();
const groups = computed(() => (theme.value.sidebar ?? []) as Item[]);

const current = (link?: string) => link !== undefined && route.path.replace(/\.html$/, "") === withBase(link);
const holdsCurrent = (item: Item): boolean => (item.items ?? []).some((child) => current(child.link) || holdsCurrent(child));
</script>

<template>
  <nav class="mobile-pages" aria-label="Pages">
    <section v-for="group in groups" :key="group.text">
      <h2>{{ group.text }}</h2>
      <ul>
        <li v-for="item in group.items" :key="item.text">
          <a v-if="item.link" :href="withBase(item.link)" :aria-current="current(item.link) ? 'page' : undefined">{{ item.text }}</a>
          <details v-else-if="item.items" :open="holdsCurrent(item)">
            <summary>{{ item.text }}</summary>
            <ul>
              <li v-for="child in item.items" :key="child.text">
                <a :href="withBase(child.link ?? '/')" :aria-current="current(child.link) ? 'page' : undefined">{{ child.text }}</a>
              </li>
            </ul>
          </details>
        </li>
      </ul>
    </section>
  </nav>
</template>

<style scoped>
.mobile-pages {
  padding-bottom: 16px;
  border-bottom: 1px solid var(--vp-c-divider);
}

h2 {
  margin: 16px 0 4px;
  font-size: 13px;
  font-weight: 600;
  color: var(--vp-c-text-2);
}

ul {
  margin: 0;
  padding: 0;
  list-style: none;
}

details ul {
  padding-left: 12px;
}

a,
summary {
  display: block;
  padding: 6px 0;
  font-size: 15px;
  line-height: 22px;
  color: var(--vp-c-text-1);
}

summary {
  cursor: pointer;
}

a[aria-current="page"] {
  color: var(--vp-c-brand-1);
  font-weight: 500;
}
</style>
