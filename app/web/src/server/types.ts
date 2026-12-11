export type ServerPage = "overview" | "clients" | "codebases" | "logs" | "settings";
export type Notify = (message: string, intent?: "success" | "error" | "info") => void;
