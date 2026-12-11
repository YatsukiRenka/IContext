import type { ActionResult } from "../shared/types";

export type ClientPage = "overview" | "connection" | "claude-code" | "codebases" | "logs" | "settings";
export interface ClientActions {
  busy: string;
  run(name: string, action: () => Promise<ActionResult>, message: string): Promise<boolean>;
}
