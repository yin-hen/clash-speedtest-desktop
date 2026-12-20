/**
 * Reusable DOM, timing, and WCAG 2.1 AA accessibility helpers for the desktop renderer.
 */

export function createEl(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined && text !== null) node.textContent = String(text);
  return node;
}

export function debounce(fn, delayMs = 150) {
  let timer = null;
  const wrapped = (...args) => {
    if (timer) clearTimeout(timer);
    timer = setTimeout(() => {
      timer = null;
      fn(...args);
    }, delayMs);
  };
  wrapped.cancel = () => {
    if (timer) {
      clearTimeout(timer);
      timer = null;
    }
  };
  wrapped.flush = (...args) => {
    wrapped.cancel();
    fn(...args);
  };
  return wrapped;
}

export function announceLive(el, message) {
  if (!el) return;
  const text = String(message || '').trim();
  if (!text) return;
  el.textContent = '';
  requestAnimationFrame(() => {
    el.textContent = text;
  });
}

const FOCUSABLE_SELECTOR = [
  'a[href]',
  'button:not([disabled])',
  'input:not([disabled]):not([type="hidden"])',
  'select:not([disabled])',
  'textarea:not([disabled])',
  '[tabindex]:not([tabindex="-1"])',
].join(',');

export function getFocusableElements(container) {
  if (!container) return [];
  return Array.from(container.querySelectorAll(FOCUSABLE_SELECTOR)).filter((el) => {
    if (!(el instanceof HTMLElement)) return false;
    if (el.closest('.hidden')) return false;
    const style = window.getComputedStyle(el);
    return style.display !== 'none' && style.visibility !== 'hidden';
  });
}

export function createModalFocusManager() {
  const stack = [];

  function open(modalEl, initialFocusEl = null) {
    if (!modalEl) return;
    const prev = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const existingIdx = stack.findIndex((entry) => entry.modalEl === modalEl);
    if (existingIdx >= 0) {
      stack.splice(existingIdx, 1);
    }
    stack.push({ modalEl, restoreEl: prev });
    modalEl.classList.remove('hidden');

    requestAnimationFrame(() => {
      const target =
        initialFocusEl && initialFocusEl instanceof HTMLElement && !initialFocusEl.disabled
          ? initialFocusEl
          : getFocusableElements(modalEl)[0];
      target?.focus();
    });
  }

  function close(modalEl) {
    if (!modalEl) return;
    const wasOpen = !modalEl.classList.contains('hidden');
    modalEl.classList.add('hidden');
    if (!wasOpen) return;

    const idx = stack.findIndex((entry) => entry.modalEl === modalEl);
    if (idx < 0) return;
    const [entry] = stack.splice(idx, 1);
    if (entry.restoreEl && entry.restoreEl.isConnected && !entry.restoreEl.disabled) {
      entry.restoreEl.focus();
    }
  }

  function getActiveModal() {
    for (let i = stack.length - 1; i >= 0; i--) {
      if (!stack[i].modalEl.classList.contains('hidden')) {
        return stack[i].modalEl;
      }
    }
    return null;
  }

  function handleTabKey(e) {
    if (e.key !== 'Tab') return false;
    const activeModal = getActiveModal();
    if (!activeModal) return false;
    const focusables = getFocusableElements(activeModal);
    if (focusables.length === 0) {
      e.preventDefault();
      return true;
    }
    const first = focusables[0];
    const last = focusables[focusables.length - 1];
    const current = document.activeElement;
    if (e.shiftKey) {
      if (current === first || !activeModal.contains(current)) {
        e.preventDefault();
        last.focus();
      }
    } else if (current === last || !activeModal.contains(current)) {
      e.preventDefault();
      first.focus();
    }
    return true;
  }

  return { open, close, getActiveModal, handleTabKey };
}

export function getMenuItems(menuEl) {
  if (!menuEl) return [];
  return Array.from(menuEl.querySelectorAll('[role="menuitem"]:not([disabled]), .dropdown-item:not([disabled])')).filter(
    (el) => el instanceof HTMLElement && !el.closest('.hidden')
  );
}

export function bindMenuKeyboardNav(menuEl, triggerEl, onClose) {
  if (!menuEl) return;
  menuEl.addEventListener('keydown', (e) => {
    const items = getMenuItems(menuEl);
    if (items.length === 0) return;
    const currentIdx = items.indexOf(document.activeElement);

    if (e.key === 'ArrowDown') {
      e.preventDefault();
      items[(currentIdx + 1) % items.length].focus();
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      items[(currentIdx - 1 + items.length) % items.length].focus();
    } else if (e.key === 'Home') {
      e.preventDefault();
      items[0].focus();
    } else if (e.key === 'End') {
      e.preventDefault();
      items[items.length - 1].focus();
    } else if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      onClose?.();
      triggerEl?.focus();
    }
  });

  triggerEl?.addEventListener('keydown', (e) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      const isHidden = menuEl.classList.contains('hidden');
      if (isHidden) return;
      const items = getMenuItems(menuEl);
      if (items.length === 0) return;
      e.preventDefault();
      (e.key === 'ArrowDown' ? items[0] : items[items.length - 1]).focus();
    }
  });
}
