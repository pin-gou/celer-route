import ModelSettingsView from "../views/modelSettingsView";

/**
 * `/workspace/config/pricing-config` is the settings-path alias of
 * `/workspace/custom-pricing` — both render the same view. Kept only so old
 * links (and the config E2E suite) keep resolving; the sidebar points at this
 * path because it lives under Settings.
 */
export default function PricingConfigPage() {
	return (
		<div className="mx-auto flex w-full max-w-7xl">
			<ModelSettingsView />
		</div>
	);
}