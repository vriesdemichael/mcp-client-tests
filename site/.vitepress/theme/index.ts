// The default theme, and mermaid diagrams drawn in the browser. The config
// turns each mermaid block into <div class="mermaid" data-source="...">; the
// layout draws them after each page change, and again when the colour scheme
// flips.
// The theme without its Inter: style.css sets the fonts.
import DefaultTheme from "vitepress/theme-without-fonts";
import "./style.css";
import { defineComponent, h, nextTick, onMounted, watch } from "vue";
import { useData, useRoute } from "vitepress";
import type { Theme } from "vitepress";

let drawn = 0;

async function drawDiagrams(dark: boolean) {
  const blocks = [...document.querySelectorAll<HTMLElement>("div.mermaid[data-source]")];
  if (blocks.length === 0) return;
  const { default: mermaid } = await import("mermaid");
  mermaid.initialize({ startOnLoad: false, theme: dark ? "dark" : "default" });
  for (const block of blocks) {
    const { svg } = await mermaid.render(`mermaid-${++drawn}`, decodeURIComponent(block.dataset.source ?? ""));
    block.innerHTML = svg;
  }
}

const Layout = defineComponent({
  setup() {
    const route = useRoute();
    const { isDark } = useData();
    const draw = () => nextTick(() => drawDiagrams(isDark.value));
    onMounted(draw);
    watch(() => route.path, draw);
    watch(isDark, draw);
    return () => h(DefaultTheme.Layout);
  },
});

export default { extends: DefaultTheme, Layout } satisfies Theme;
