import * as React from "react";

export const buttonVariants = { default: "bg-primary", outline: "border" };

export function Button({ variant = "default", ...props }: { variant?: keyof typeof buttonVariants }) {
  return <button className={buttonVariants[variant]} {...props} />;
}
