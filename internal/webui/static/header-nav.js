// Header navigation helpers: the Settings disclosure and the view strip.
// app.js imports this module statically, so it imports nothing itself.

// createDisclosure wires a disclosure button to the panel of links it
// controls (the WAI-ARIA disclosure pattern, not a menu: the items are
// ordinary links). Escape and tabbing out are handled on the container, which
// holds the button and the panel, so a key pressed in a modal dialog never
// reaches it. An Escape that closes the panel stops there, so a view's own
// Escape handler (Overview's resource detail) does not act on it too.
// Opening focuses the button, because Safari does not focus a clicked button
// and Escape would then land outside the container. Escape, and choosing the
// link to the page already shown (no route change follows to move focus),
// return focus to the button; choosing another link, tabbing out, and a click
// outside close the panel and leave focus to the route or where it went.
// label holds the button's name; page holds the current page's suffix, which
// phones hide, so the full name also goes in aria-label.
export function createDisclosure({ container, button, label, page, panel, doc }) {
  const isOpen = () => button.getAttribute('aria-expanded') === 'true';
  const setOpen = (open) => {
    button.setAttribute('aria-expanded', String(open));
    panel.hidden = !open;
  };
  const close = ({ focusButton = false } = {}) => {
    if (!isOpen()) return;
    setOpen(false);
    if (focusButton) button.focus();
  };

  button.addEventListener('click', () => {
    const open = !isOpen();
    setOpen(open);
    if (open) button.focus();
  });
  container.addEventListener('keydown', (event) => {
    if (event.key !== 'Escape' || !isOpen()) return;
    event.preventDefault();
    event.stopPropagation();
    close({ focusButton: true });
  });
  // A null relatedTarget is not "outside": Safari does not focus a link on
  // click, so closing then would hide the link before its click lands. The
  // document click below covers pointer dismissal.
  container.addEventListener('focusout', (event) => {
    const next = event.relatedTarget;
    if (next && !container.contains(next)) close();
  });
  panel.addEventListener('click', (event) => {
    const link = event.target?.closest?.('a');
    if (link) close({ focusButton: link.getAttribute('aria-current') === 'page' });
  });
  doc.addEventListener('click', (event) => {
    if (isOpen() && !container.contains(event.target)) close();
  });

  return {
    close,
    isOpen,
    // showCurrent names the current page on the button when it is one of the
    // panel's visible links, so the closed control still says where you are.
    showCurrent() {
      const current = panel.querySelector('a[aria-current="page"]:not([hidden])');
      if (current) {
        const name = current.textContent.trim();
        button.dataset.active = '';
        page.textContent = `: ${name}`;
        button.setAttribute('aria-label', `${label.textContent}: ${name}`);
      } else {
        delete button.dataset.active;
        page.textContent = '';
        button.removeAttribute('aria-label');
      }
    },
  };
}

// createViewStrip keeps the current link of a sideways-scrolling strip in
// view: when the route changes, and whenever the strip's width changes, such
// as a page scrollbar appearing once the view loads or a phone rotating.
// A route change reveals in the next frame. Measured at once, it can read a
// layout that is never painted (the old view half torn down, no scrollbar),
// and the observer, which compares painted sizes, would not correct it.
export function createViewStrip(strip, {
  Observer = globalThis.ResizeObserver,
  nextFrame = globalThis.requestAnimationFrame,
} = {}) {
  let current = null;
  const reveal = () => {
    if (current) revealInStrip(strip, current);
  };
  if (typeof Observer === 'function') new Observer(reveal).observe(strip);
  return {
    show(link) {
      current = link;
      if (typeof nextFrame === 'function') nextFrame(reveal);
      else reveal();
    },
  };
}

// revealInStrip scrolls a sideways-scrolling strip just far enough to show
// link. It moves only the strip, never the page, unlike scrollIntoView.
export function revealInStrip(strip, link) {
  if (typeof strip?.getBoundingClientRect !== 'function' || typeof link?.getBoundingClientRect !== 'function') return;
  const box = strip.getBoundingClientRect();
  const item = link.getBoundingClientRect();
  if (item.left < box.left) strip.scrollLeft -= box.left - item.left;
  else if (item.right > box.right) strip.scrollLeft += item.right - box.right;
}
