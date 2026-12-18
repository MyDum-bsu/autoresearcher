export const presets = {
  'orca-obsidian': 'Orca Obsidian', graphite: 'Graphite', 'warm-paper': 'Warm Paper', 'high-contrast': 'High-Contrast Ink',
}
export const accents = ['emerald', 'sage', 'amber', 'neutral', 'terracotta'] as const
export const contrasts = ['standard', 'crisp', 'high'] as const
export type Preferences = {
  preset: keyof typeof presets
  surface_tone: number
  accent: typeof accents[number]
  contrast: typeof contrasts[number]
}
export const defaults: Preferences = { preset: 'orca-obsidian', surface_tone: 0, accent: 'emerald', contrast: 'standard' }
export const planes = ['well', 'rail', 'canvas', 'panel', 'surface', 'lift', 'hover'] as const
const fields = [...planes, 'rule', 'line', 'ink', 'muted', 'soft', 'accent'] as const
const palettes = {
  'orca-obsidian': ['09090B','0B0B0D','0E0E10','141416','18181A','1E1E20','1B1B1D','222224','2E2E30','ECECE8','B5B5B8','8B8B90','6EC89F'],
  graphite: ['111316','141619','16181B','1B1D20','202225','26282B','232528','2A2D31','383B40','F0F2F4','B8BDC4','8F969F','78CFA7'],
  'warm-paper': ['EEECE7','F3F1EC','F6F4EF','FAF9F5','F4F2EC','EFECE5','F0EDE7','DEDAD1','C6C2B9','1E1B18','4E5053','66686B','146148'],
  'high-contrast': ['050506','08080A','0A0A0C','0C0C0E','111113','1A1A1C','161618','38383A','5B5B60','FFFFFF','D4D4D8','A8A8AE','7EE2B2'],
}
const swatches = {
  sage: ['B3C79B','465D30'], amber: ['E3B26E','824A09'], neutral: ['D2D2D2','393939'], terracotta: ['EBA089','893C29'],
}

function shift(hex: string, n: number) {
  return '#' + hex.replace(/../g, pair => Math.max(0, Math.min(255, parseInt(pair, 16) + n)).toString(16).padStart(2, '0')).toUpperCase()
}

export function tokens(p: Preferences) {
  const light = p.preset === 'warm-paper'
  const tone = Math.max(-2, Math.min(2, Math.round(p.surface_tone)))
  const contrast = contrasts.indexOf(p.contrast) * (light ? -1 : 1)
  // Move all channels together; compensate ink only when the surface moves toward it.
  const surface = tone * (light ? 2 : 3)
  const ink = contrast * 10 + (light ? Math.min(0, tone) * 3 : Math.max(0, tone) * 2)
  const result = {} as Record<typeof fields[number], string>
  fields.forEach((key, i) => {
    const amount = i < planes.length ? surface : i < 9 ? surface + contrast * 12 : ink
    result[key] = shift(palettes[p.preset][i], amount)
  })
  if (p.accent !== 'emerald') result.accent = shift(swatches[p.accent][light ? 1 : 0], ink)
  return result
}

export function applyTheme(p: Preferences) {
  const root = document.documentElement
  root.dataset.preset = p.preset
  root.style.colorScheme = p.preset === 'warm-paper' ? 'light' : 'dark'
  for (const [name, hex] of Object.entries(tokens(p))) root.style.setProperty(`--${name}`, hex)
}
