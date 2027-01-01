import * as React from "react";
import { cva, type VariantProps } from "class-variance-authority";

import { cn } from "@/lib/utils";

// The one look of a banner: the same radius, border and room, and the soft tint of what it says.
const alertVariants = cva("rounded-lg border px-4 py-3 text-sm [overflow-wrap:anywhere]", {
  variants: {
    variant: {
      destructive: "border-destructive-border bg-destructive-soft text-destructive-text",
      warning: "border-warning-border bg-warning-soft text-warning-foreground",
      success: "border-success-border bg-success-soft text-success",
      // What is only to be known, such as a server that does not answer.
      muted: "border-border bg-muted text-muted-foreground",
    },
    size: {
      default: "",
      compact: "px-3 py-2",
    },
  },
  defaultVariants: { variant: "destructive", size: "default" },
});

const Alert = React.forwardRef<
  HTMLDivElement,
  React.HTMLAttributes<HTMLDivElement> & VariantProps<typeof alertVariants>
>(({ className, variant, size, ...props }, ref) => (
  <div ref={ref} role="alert" className={cn(alertVariants({ variant, size }), className)} {...props} />
));
Alert.displayName = "Alert";

export { Alert, alertVariants };
