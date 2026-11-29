import * as React from "react";
import * as ProgressPrimitive from "@radix-ui/react-progress";

import { cn } from "@/lib/utils";

/**
 * Progress bar.
 *
 * `value` is forwarded to the Radix root on purpose: the root derives
 * `aria-valuenow` / `data-state` from it, and without it assistive tech (and
 * Lighthouse's `aria-progressbar-name` / `aria-valuenow` checks) see an
 * indeterminate, value-less progressbar.
 *
 * `indicatorClassName` lets a caller tone the filled bar (e.g. amber for
 * "approaching a limit", destructive for "over it") without losing the shared
 * track styling.
 */
function Progress({
	className,
	value,
	indicatorClassName,
	...props
}: React.ComponentProps<typeof ProgressPrimitive.Root> & { indicatorClassName?: string }) {
	return (
		<ProgressPrimitive.Root
			data-slot="progress"
			value={value}
			className={cn("bg-primary/20 relative h-2 w-full overflow-hidden rounded-full", className)}
			{...props}
		>
			<ProgressPrimitive.Indicator
				data-slot="progress-indicator"
				className={cn("bg-primary h-full w-full flex-1 transition-all", indicatorClassName)}
				style={{ transform: `translateX(-${100 - (value ?? 0)}%)` }}
			/>
		</ProgressPrimitive.Root>
	);
}

export { Progress };