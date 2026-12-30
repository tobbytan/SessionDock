import type { Project } from '../bindings/sessiondock/internal/app/models'
import type { Session } from '../bindings/sessiondock/internal/model/models'

export interface TreeNode {
  project: Project
  sessions: Session[]
  lastActive: number
  depth: number
  children: TreeNode[]
}
