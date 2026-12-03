import type { APIRoute } from "astro";

// Generated, so the sitemap address follows SITE_URL instead of naming a domain in the repository.
export const GET: APIRoute = ({ site }) =>
  new Response(`User-agent: *\nAllow: /\n\nSitemap: ${new URL("/sitemap.xml", site).href}\n`, {
    headers: { "Content-Type": "text/plain; charset=utf-8" },
  });
