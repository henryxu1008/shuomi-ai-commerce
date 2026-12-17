import "./screen.css";

export default function Layout({ children }: { children: React.ReactNode }) {
  return <html lang="zh-CN"><head><title>硕米 · 商品标题</title></head><body>{children}</body></html>;
}
