// Run on the element that holds a page (an iframe or a webview): how much of
// the held page's width is in sight, as the CSS pixel, from the held page's
// left edge, at which sight ends to the right. Every box around the element
// that cuts off what lies past it, and the window, end it.
(el) => {
  const style = getComputedStyle(el), own = el.getBoundingClientRect();
  const left = own.left + parseFloat(style.borderLeftWidth) + parseFloat(style.paddingLeft);
  let right = Math.min(innerWidth, own.right - parseFloat(style.borderRightWidth) - parseFloat(style.paddingRight));
  for (let box = el; box; box = box.parentElement) {
    const now = getComputedStyle(box), edge = box.getBoundingClientRect();
    if (box !== el && box !== document.body && box !== document.documentElement && now.overflowX !== "visible") {
      right = Math.min(right, edge.left + box.clientLeft + box.clientWidth);
    }
    const inset = /^inset\(([^)]*)\)/.exec(now.clipPath);
    if (inset) {
      const sides = inset[1].split(" round ")[0].trim().split(/\s+/);
      const side = sides[1] ?? sides[0];
      right = Math.min(right, edge.right - (side.endsWith("%") ? parseFloat(side) / 100 * edge.width : parseFloat(side) || 0));
    }
  }
  return right - left;
}
