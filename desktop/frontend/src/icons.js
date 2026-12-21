// Line icons drawn for the window, in the style of Breeze's: 16px, one
// stroke, round ends.
const s = (d) => `<svg class="icon" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round">${d}</svg>`
export const icons = {
  terminal: s('<rect x="1.5" y="2.5" width="13" height="11" rx="2"/><path d="M4.5 6l2 2-2 2M8.5 10.5h3"/>'),
  editor: s('<path d="M4 1.5h5.5L13 5v9.5H4z"/><path d="M9.5 1.5V5H13M6 8h5M6 10.5h5"/>'),
  inspector: s('<path d="M2 3.5h12M2 8h5M2 12.5h5"/><circle cx="11" cy="10" r="2.8"/><path d="M13 12l1.8 1.8"/>'),
  save: s('<path d="M2.5 2.5h9l2 2v9h-11z"/><path d="M5 2.5v3.5h5V2.5M5 13.5v-4h6v4"/>'),
  refresh: s('<path d="M13 8a5 5 0 1 1-1.5-3.6M13 2.5V5h-2.5"/>'),
  clear: s('<circle cx="8" cy="8" r="5.5"/><path d="M4.2 11.8l7.6-7.6"/>'),
  play: s('<path d="M5 3l8 5-8 5z"/>'),
  stop: s('<rect x="4" y="4" width="8" height="8" rx="1"/>'),
  pick: s('<path d="M2.5 9.5v-7h7M6 6l7.5 2.5-3 1-1 3z"/>'),
  zoomin: s('<circle cx="7" cy="7" r="4.5"/><path d="M10.5 10.5l3 3M5 7h4M7 5v4"/>'),
  zoomout: s('<circle cx="7" cy="7" r="4.5"/><path d="M10.5 10.5l3 3M5 7h4"/>'),
  fit: s('<path d="M2.5 6V2.5H6M10 2.5h3.5V6M13.5 10v3.5H10M6 13.5H2.5V10"/>'),
  globe: s('<circle cx="8" cy="8" r="6"/><path d="M2 8h12M8 2c2 2 2 10 0 12M8 2c-2 2-2 10 0 12"/>'),
  plug: s('<path d="M6 2v3M10 2v3M4.5 5h7v2.5a3.5 3.5 0 0 1-7 0zM8 11v3"/>'),
}
