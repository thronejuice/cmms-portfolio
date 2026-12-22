/** Chosen when the app is built. `http` talks to the Go API; anything else is the demo, which keeps its data in the browser. */
export const HTTP = process.env.NEXT_PUBLIC_API_MODE === "http";
