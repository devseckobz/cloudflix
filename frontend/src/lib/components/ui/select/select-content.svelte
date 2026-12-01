<script lang="ts">
	import { Select as SelectPrimitive } from "bits-ui";
	import { cn, type WithoutChild } from "$lib/utils.js";
	import type { WithoutChildrenOrChild } from "$lib/utils.js";
	import SelectPortal from "./select-portal.svelte";
	import type { ComponentProps } from "svelte";

	let {
		ref = $bindable(null),
		class: className,
		sideOffset = 4,
		// bits-ui defaults this to 0, so a menu long enough to hit the screen
		// edge was sized and shifted flush against it, with its first row
		// sliced by the window. A small margin keeps a full frame around it.
		collisionPadding = 8,
		portalProps,
		children,
		preventScroll = true,
		...restProps
	}: WithoutChild<SelectPrimitive.ContentProps> & {
		portalProps?: WithoutChildrenOrChild<ComponentProps<typeof SelectPortal>>;
	} = $props();
</script>

<SelectPortal {...portalProps}>
	<SelectPrimitive.Content
		bind:ref
		{sideOffset}
		{collisionPadding}
		{preventScroll}
		data-slot="select-content"
		class={cn(
			"bg-popover text-popover-foreground data-open:animate-in data-closed:animate-out data-closed:fade-out-0 data-open:fade-in-0 data-closed:zoom-out-95 data-open:zoom-in-95 data-[side=bottom]:slide-in-from-top-2 data-[side=left]:slide-in-from-right-2 data-[side=right]:slide-in-from-left-2 data-[side=top]:slide-in-from-bottom-2 ring-foreground/10 min-w-36 rounded-lg shadow-md ring-1 duration-100 relative z-50 max-h-(--bits-select-content-available-height) origin-(--bits-select-content-transform-origin) overflow-x-hidden overflow-y-auto",
			className
		)}
		{...restProps}
	>
		<!-- No ScrollUp/DownButton: their only job is hover-to-autoscroll, and
		     bits-ui fires onAutoScroll from onpointermove. A long language list
		     therefore scrolled itself under a stationary mouse, which made the
		     menu impossible to read. The viewport scrolls normally with the
		     wheel or trackpad instead. -->
		<!-- The viewport stretches to the full height of its content with
		     max-h-none. Left to shrink-to-fit it settled ~10px short of the
		     content, so the last language rendered with part of its glyphs shorn
		     off and an empty strip of popover sat beneath it. The content's own
		     max-h-(--bits-select-content-available-height) is what limits the
		     menu and turns the overflow into a scroll.
		     The `.optional` selector only exists to keep tailwind from dropping
		     max-h-none as redundant against scroll-my-1; both are wanted. -->
		<SelectPrimitive.Viewport
			class={cn(
				"w-full min-w-(--bits-select-anchor-width) scroll-my-1 optional:data-select-viewport max-h-none"
			)}
		>
			{@render children?.()}
		</SelectPrimitive.Viewport>
	</SelectPrimitive.Content>
</SelectPortal>
