export const presets = { dark: 'Dark', light: 'Light' } as const
export const accents = ['neutral', 'stone', 'ochre', 'slate', 'terracotta', 'sage'] as const
export const contrasts = ['standard', 'crisp', 'high'] as const
export type Appearance = {
  preset: keyof typeof presets
  surface_tone: number
  accent: typeof accents[number] | `#${string}`
  contrast: typeof contrasts[number]
}
export type CustomTheme = Omit<Appearance, 'preset'> & { id: string; name: string; base: Appearance['preset'] }
export type Preferences = Appearance & { active_theme_id?: string; custom_themes: CustomTheme[] }
export const defaults: Preferences = { preset: 'dark', surface_tone: 0, accent: 'neutral', contrast: 'standard', custom_themes: [] }
// A packaged client can start against a server that has not yet upgraded its
// SQLite preferences endpoint. Read its legacy colors without selecting mint.
export type StoredPreferences = Omit<Preferences, 'preset' | 'accent' | 'custom_themes'> & {
  preset: Appearance['preset'] | 'orca-obsidian' | 'graphite' | 'high-contrast' | 'warm-paper'
  accent: Appearance['accent'] | 'emerald' | 'amber'
  custom_themes?: CustomTheme[]
}
export function readPreferences(p: StoredPreferences): Preferences {
  return {
    ...p, preset: p.preset === 'light' || p.preset === 'warm-paper' ? 'light' : 'dark',
    accent: p.accent === 'emerald' ? 'neutral' : p.accent === 'amber' ? 'ochre' : p.accent,
    custom_themes: p.custom_themes ?? [],
  }
}

export const planes = ['well', 'rail', 'canvas', 'panel', 'surface', 'lift', 'hover'] as const
const fields = [...planes, 'rule', 'line', 'ink', 'muted', 'soft'] as const
// The specified #85858A is a marker, not text (Lc 35.99 on lift). Raise all
// channels by five for soft text. Cap the blue channel of line at red + 3.
const palettes = {
  dark: ['050506','070708','0A0A0B','0F0F11','141416','1A1A1C','171719','1E1E21','2C2C2F','F2F2EE','B4B4B8','8A8A8F'],
  light: ['EEECE7','F3F1EC','F6F4EF','FAF9F5','F4F2EC','EFECE5','F0EDE7','DEDAD1','C6C2B9','1E1B18','4E5053','66686B'],
}
const details = {
  dark: {
    'grid-dot': 'rgba(255, 255, 255, 0.085)',
    'syn-kw': '#DFAB9F', 'syn-tactic': '#A3C6AA', 'syn-type': '#A4C1DD', 'syn-op': '#D0BD91', 'syn-num': '#E2AD79',
  },
  light: {
    'grid-dot': 'rgba(30, 27, 24, 0.11)',
    'syn-kw': '#8A3E3E', 'syn-tactic': '#376347', 'syn-type': '#405C7C', 'syn-op': '#75551B', 'syn-num': '#8D490F',
  },
} as const
const swatches = {
  neutral: ['D4D4CE','2E2D2A'], stone: ['C7BAAE','56493E'], ochre: ['D2B684','765019'],
  slate: ['AABBCB','435565'], terracotta: ['DCAE9E','813E34'], sage: ['A6C1AF','365F4A'],
}

function shift(hex: string, n: number) {
  return '#' + hex.replace(/../g, pair => Math.max(0, Math.min(255, parseInt(pair, 16) + n)).toString(16).padStart(2, '0')).toUpperCase()
}

function accentColor(accent: Appearance['accent'], light: boolean) {
  if (accents.includes(accent as typeof accents[number])) return '#' + swatches[accent as keyof typeof swatches][light ? 1 : 0]
  if (!/^#[0-9a-f]{6}$/i.test(accent)) return '#' + swatches.neutral[light ? 1 : 0]
  // Preserve the chosen hex in preferences. Adjust only the rendered color if
  // needed: these luminance bounds guarantee Lc 60 even at the extreme tones.
  const raw = accent.slice(1)
  for (let delta = 0; delta < 255; delta += 3) {
    const color = shift(raw, light ? -delta : delta)
    const [r,g,b] = color.slice(1).match(/../g)!.map(pair => (parseInt(pair, 16) / 255) ** 2.4)
    const y = .2126729 * r + .7151522 * g + .072175 * b
    if (light ? y <= .14 : y >= .44) return color
  }
  return '#' + swatches.neutral[light ? 1 : 0]
}

export function tokens(p: Appearance) {
  const light = p.preset === 'light'
  const tone = Math.max(-2, Math.min(2, Math.round(p.surface_tone)))
  const contrast = contrasts.indexOf(p.contrast) * (light ? -1 : 1)
  const surface = tone * (light ? 2 : 3)
  const ink = contrast * 10 + (light ? Math.min(0, tone) * 3 : Math.max(0, tone) * 2)
  const result = {} as Record<typeof fields[number], string>
  fields.forEach((key, i) => {
    const amount = i < planes.length ? surface : i < 9 ? surface + contrast * 12 : ink
    result[key] = shift(palettes[p.preset][i], amount)
  })
  return { ...result, accent: accentColor(p.accent, light), ...details[p.preset] }
}

export function applyTheme(p: Appearance) {
  const root = document.documentElement
  root.dataset.preset = p.preset
  root.style.colorScheme = p.preset
  for (const [name, value] of Object.entries(tokens(p))) root.style.setProperty(`--${name}`, value)
}
