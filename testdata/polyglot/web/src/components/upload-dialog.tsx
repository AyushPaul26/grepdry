import React, { forwardRef, memo } from "react";

/** Modal to upload documents, with retry of failed files. */
export const UploadDialog = memo(
  forwardRef<HTMLDivElement, Props>(function UploadDialog({ open, onClose }: Props, ref) {
    return <div ref={ref} />;
  }),
);

/** Badge that shows a status colour. */
const StatusBadge = ({
  status,
  label,
}: BadgeProps) => <span>{label}</span>;
export default React.memo(StatusBadge);

/** Card with a title. */
export const Card: React.FC<CardProps> = ({ title }) => <div>{title}</div>;

/** Catches render errors. */
export class ErrorBoundary extends React.Component<Props> {}

export function Undescribed() { return <div />; }

/** Formats a label. */
export function labelFor(status: string) { return status; }
