import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  // Isolated Edge screenshots should show the application without the Next development badge.
  ...(process.env.PLATFORM_PROVIDER_FIDELITY_EVIDENCE==="1"?{devIndicators:false as const}:{}),
  allowedDevOrigins: ["127.0.0.1", "localhost"],
  output: "standalone",
  logging: {
    incomingRequests: {
      ignore: [
        /^\/workbench\/stores\/(?:shein|tiktokshop|walmart)\/callback(?:\?|$)/,
        /^\/workbench\/stores\/amazon\/(?:login|redirect)\/?(?:\?|$)/,
      ],
    },
  },
  async headers() {
    const callbacks = [
      ...["shein", "tiktokshop", "walmart"].map((platform) => `/workbench/stores/${platform}/callback`),
      "/workbench/stores/amazon/login",
      "/workbench/stores/amazon/redirect",
    ];
    return callbacks.map((source) => ({
      source,
      headers: [
        { key: "Referrer-Policy", value: "no-referrer" },
        { key: "Cache-Control", value: "private, no-store" },
        { key: "X-Content-Type-Options", value: "nosniff" },
      ],
    }));
  },
  images: {
    remotePatterns: [
      {
        protocol: "https",
        hostname: "cdn.sdspod.com",
      },
      {
        protocol: "http",
        hostname: "cdn.sdspod.com",
      },
      {
        protocol: "http",
        hostname: "e.sdspod.com",
      },
      {
        protocol: "https",
        hostname: "e.sdspod.com",
      },
      {
        protocol: "https",
        hostname: "static-photo-center-prov.oss-cn-hangzhou.aliyuncs.com",
      },
    ],
  },
};

export default nextConfig;
