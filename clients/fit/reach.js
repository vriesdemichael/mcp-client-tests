// Run in a view's own page: how wide the page's frame is, and how far to the
// right its content reaches, in CSS pixels from the page's left edge. Content
// is what a person sees of it: text, pictures and controls. What a box of the
// view's own cuts off or scrolls counts up to that box's edge, because the
// view chose it, and a person can scroll it. What the page itself cuts off
// counts in full.
() => {
  const drawn = "img, svg, canvas, video, iframe, input, button, select, textarea";
  let reach = 0;
  const count = (rects, from) => {
    let least = -Infinity, most = Infinity;
    for (let box = from; box && box !== document.body && box !== document.documentElement; box = box.parentElement) {
      if (getComputedStyle(box).overflowX === "visible") continue;
      const edge = box.getBoundingClientRect();
      least = Math.max(least, edge.left);
      most = Math.min(most, edge.right);
    }
    for (const rect of rects) {
      // A box of a pixel holds text for a screen reader alone.
      if (Math.min(rect.right, most) - Math.max(rect.left, least) > 1 && rect.height > 1) {
        reach = Math.max(reach, Math.min(rect.right, most) + scrollX);
      }
    }
  };
  const seen = (el) => el.checkVisibility ? el.checkVisibility({ visibilityProperty: true, opacityProperty: true }) : true;
  const texts = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  const range = document.createRange();
  for (let text = texts.nextNode(); text; text = texts.nextNode()) {
    if (!text.data.trim() || !seen(text.parentElement)) continue;
    range.selectNodeContents(text);
    count(range.getClientRects(), text.parentElement);
  }
  for (const el of document.body.querySelectorAll(drawn)) if (seen(el)) count([el.getBoundingClientRect()], el.parentElement);
  return { frame: innerWidth, reach: Math.round(reach) };
}
