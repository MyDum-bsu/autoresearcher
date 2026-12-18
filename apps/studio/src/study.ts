import { createContext, useContext } from 'react'
import type { Anchor, Capabilities, Claim, Declaration, LeanIndex, Paper, Run, Tab } from './model'

export type View = {
  tab: Tab; nodeId?: string; claimId?: string; paper?: Paper; focus?: Claim; anchor?: Anchor; file?: string; wrap?: boolean
  intent?: 'Note' | 'Hint' | 'Verdict'
}
export interface Study {
  run: Run; lean: LeanIndex; node?: Declaration; claim?: Claim; view: View; caps: Capabilities
  leanError?: string; retryLean: () => void
  inspect: (patch: Partial<View>) => void
  jump: (id: string) => void
  read: (paper: Paper, focus?: Claim) => void
  annotate: (anchor: string, revision: string) => void
}
export const StudyContext = createContext<Study | null>(null)
export function useStudy() {
  const study = useContext(StudyContext)
  if (!study) throw new Error('Run required')
  return study
}
