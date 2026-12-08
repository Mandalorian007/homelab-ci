import { ThemeToggle } from "@/components/shell/theme-toggle"

export default function AuthLayout({ children }: LayoutProps<"/">) {
  return (
    <div className="relative flex min-h-svh flex-col items-center justify-center bg-muted/40 px-4 py-12">
      <div className="absolute top-3 right-3">
        <ThemeToggle />
      </div>
      {children}
    </div>
  )
}
