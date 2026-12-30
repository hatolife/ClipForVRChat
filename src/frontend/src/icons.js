const paths = {
  search: 'M9 4a5 5 0 1 0 0 10a5 5 0 0 0 0-10M13 13l4 4',
  settings: 'M3 6h7M14 6h3M3 14h3M10 14h7M12 4a2 2 0 1 0 0 4a2 2 0 0 0 0-4M8 12a2 2 0 1 0 0 4a2 2 0 0 0 0-4',
  mini: 'M3 5.5A1.5 1.5 0 0 1 4.5 4h11A1.5 1.5 0 0 1 17 5.5v9a1.5 1.5 0 0 1-1.5 1.5h-11A1.5 1.5 0 0 1 3 14.5zM10 10.5h7M10 10.5V16',
  expand: 'M11 4h5v5M16 4l-6 6M9 5H4v11h11v-5',
  pin: 'M7.5 3.5h5l-.6 5 2.6 2.8h-9l2.6-2.8zM10 11.3V17',
  check: 'M5 10.5l3.5 3.5L15 7',
  close: 'M5 5l10 10M15 5L5 15',
  back: 'M12 4.5L6.5 10l5.5 5.5',
  up: 'M5 12.5L10 7l5 5.5',
  down: 'M5 7.5l5 5.5 5-5.5',
  plus: 'M10 4v12M4 10h12',
  drop: 'M10 13V3.5M6.5 7L10 3.5L13.5 7M3.5 12.5v2a2 2 0 0 0 2 2h9a2 2 0 0 0 2-2v-2'
}

export const AppIcon = {
  name: 'AppIcon',
  props: { name: { type: String, required: true } },
  computed: { path() { return paths[this.name] || '' } },
  template: `
    <svg viewBox="0 0 20 20" aria-hidden="true"><path :d="path" /></svg>
  `
}
