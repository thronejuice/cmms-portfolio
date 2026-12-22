// Plain JavaScript on purpose: `next start` reads this file, and the production image has no TypeScript. It would download it at every start.
const HTTP = process.env.NEXT_PUBLIC_API_MODE === "http";
// Only the server uses this address. Next.js reads it when it builds.
const API_URL = process.env.API_URL ?? "http://127.0.0.1:8080";

// Next.js puts its start-up scripts in the page, so inline scripts stay allowed; nothing may load from or send to another site.
const CSP = ["default-src 'self'", "script-src 'self' 'unsafe-inline'", "style-src 'self' 'unsafe-inline'", "img-src 'self' data: blob:", "object-src 'none'", "base-uri 'none'", "form-action 'self'", "frame-ancestors 'none'"].join("; ");

/** @type {import("next").NextConfig} */
const nextConfig = {
  poweredByHeader: false,
  rewrites: async () => (HTTP ? [{ source: "/api/:path*", destination: `${API_URL}/api/:path*` }] : []),
  headers: async () => [{
    source: "/:path*",
    headers: [
      { key: "X-Content-Type-Options", value: "nosniff" }, { key: "Referrer-Policy", value: "same-origin" }, { key: "Permissions-Policy", value: "geolocation=(), microphone=()" },
      // The development server needs eval, and Vercel's preview toolbar loads from its own site.
      ...(HTTP && process.env.NODE_ENV === "production" ? [{ key: "Content-Security-Policy", value: CSP }, { key: "X-Frame-Options", value: "DENY" }] : []),
    ],
  }],
};

export default nextConfig;
