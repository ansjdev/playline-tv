// Playline TV, "Esticar o site": served with the site, at the end of its page.
//
// Some pages are drawn at a fixed size (a 1920x1080 panel, say) and scale that stage evenly
// until it fits the window, which leaves empty bands when the area is wider or taller than the
// drawing. This finds that stage, makes it as wide or as tall as the area's shape asks, keeping
// the other side, and scales it evenly: nothing is distorted, the page just gets more room. A
// page that already follows the window has no such stage and is left alone.
(function () {
  'use strict';
  var stage = null;
  var baseW = 0, baseH = 0, extraW = 0, extraH = 0;
  var last = '';
  var timer = 0;
  var announced = false;

  // the scale of an even transform (no rotation, same on both axes), 0 otherwise
  function evenScale(el) {
    var m = /^matrix\(([^)]+)\)$/.exec(getComputedStyle(el).transform || '');
    if (!m) return 0;
    var p = m[1].split(',').map(Number);
    if (Math.abs(p[1]) > 1e-6 || Math.abs(p[2]) > 1e-6 || Math.abs(p[0] - p[3]) > 1e-4 || !(p[0] > 0)) return 0;
    return p[0];
  }

  // the stage: an absolutely placed element, scaled evenly, that fills the window's width or height
  function findStage() {
    var vw = innerWidth, vh = innerHeight, best = null, area = 0;
    var els = document.querySelectorAll('body > *, body > * > *');
    for (var i = 0; i < els.length; i++) {
      var el = els[i];
      var pos = getComputedStyle(el).position;
      if (pos !== 'absolute' && pos !== 'fixed') continue;
      var s = evenScale(el), w = el.offsetWidth, h = el.offsetHeight;
      if (!s || !w || !h) continue;
      if (Math.abs(w * s - vw) > 2 && Math.abs(h * s - vh) > 2) continue;
      if (w * h > area) {
        area = w * h;
        best = el;
      }
    }
    return best;
  }

  function fit() {
    timer = 0;
    if (!stage || !stage.isConnected) {
      stage = findStage();
      if (!stage) return;
      var cs = getComputedStyle(stage);
      baseW = stage.offsetWidth;
      baseH = stage.offsetHeight;
      extraW = baseW - parseFloat(cs.width); // padding and border when the page uses content-box
      extraH = baseH - parseFloat(cs.height);
      new MutationObserver(function () {
        if (stage && stage.style.cssText !== last) schedule(); // the page placed it again
      }).observe(stage, { attributes: true, attributeFilter: ['style'] });
    }
    var vw = innerWidth, vh = innerHeight;
    if (!vw || !vh) return;
    var w = Math.max(baseW, Math.round((baseH * vw) / vh));
    var h = Math.max(baseH, Math.round((baseW * vh) / vw));
    var s = Math.min(vw / w, vh / h);
    var st = stage.style;
    st.width = w - extraW + 'px';
    st.height = h - extraH + 'px';
    st.transformOrigin = '0 0';
    st.transform = 'scale(' + s + ')';
    st.left = (vw - w * s) / 2 + 'px';
    st.top = (vh - h * s) / 2 + 'px';
    last = st.cssText;
    if (!announced) {
      // once: pages that lay their contents out on resize do it again for the new room
      announced = true;
      dispatchEvent(new Event('resize'));
    }
  }

  function schedule() {
    if (!timer) timer = setTimeout(fit, 0);
  }

  // registered after the page's own handlers, so this runs last on every resize
  addEventListener('resize', fit);
  addEventListener('load', fit);
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', fit);
  fit();
  // pages that place their stage a little later
  setTimeout(fit, 1000);
  setTimeout(fit, 3000);
})();
