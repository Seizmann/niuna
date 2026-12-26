export type Route =
  | "overview"
  | "installations"
  | "users"
  | "invites"
  | "models"
  | "billing"
  | "settings";

export const ROUTES: Route[] = [
  "overview",
  "installations",
  "users",
  "invites",
  "models",
  "billing",
  "settings",
];

export function routeFromHash(hash: string): Route {
  const name = hash.replace(/^#\/?/, "").split(/[/?]/)[0];
  return (ROUTES as string[]).includes(name ?? "")
    ? (name as Route)
    : "overview";
}
