import type { ConversationTurn } from "../llm/types.js";

export interface Session {
  id: string;
  turns: ConversationTurn[];
}

export function createSession(id = crypto.randomUUID()): Session {
  return { id, turns: [] };
}

export function addTurn(session: Session, turn: ConversationTurn): Session {
  return { ...session, turns: [...session.turns, turn] };
}
