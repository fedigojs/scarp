// Environment tags for database connections: label and color shown in the connection list
// and above the SQL console.

export type DbEnv = "" | "dev" | "test" | "staging" | "production";

export const DB_ENVS: { id: DbEnv; label: string; short: string; color: string }[] = [
  { id: "", label: "None", short: "", color: "" },
  { id: "dev", label: "Development", short: "DEV", color: "#4fb878" },
  { id: "test", label: "Test", short: "TEST", color: "#5894f6" },
  { id: "staging", label: "Staging", short: "STAGE", color: "#d89a4a" },
  { id: "production", label: "Production", short: "PROD", color: "#de5d68" },
];

export function envInfo(env: string) {
  return DB_ENVS.find((e) => e.id === env) ?? DB_ENVS[0];
}

/** The color a connection is marked with: its own, else its environment's, else none. */
export function connColor(c: { color?: string; env?: string } | null | undefined): string {
  if (!c) return "";
  return c.color || envInfo(c.env ?? "").color;
}

export const PASSWORD_REQUIRED = "password required";

export function isPasswordRequired(message: string): boolean {
  return message.toLowerCase().startsWith(PASSWORD_REQUIRED);
}
