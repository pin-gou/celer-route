import { CommandDialog, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command";
import {
	MEMBER_COMMAND_PALETTE_OPEN_EVENT,
	buildMemberSearchEntries,
	buildMemberTeamSearchEntries,
	groupMemberSearchEntries,
	resolveMemberNavSections,
	searchMemberEntries,
	type MemberSearchEntry,
	type MemberTeamLike,
} from "@/lib/navigation/memberNav";
import { useNavigate } from "@tanstack/react-router";
import { useCallback, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";

/**
 * Member-portal quick navigation palette (⌘K / Ctrl+K).
 *
 * Searches member-scoped destinations only (the member nav registry plus team
 * workspaces the signed-in user owns or administers). It never calls admin
 * APIs or renders admin command-palette test ids, and reuses the member data
 * already loaded by `MemberShell`.
 */
export function MemberCommandPalette({ teams = [] }: { teams?: MemberTeamLike[] }) {
	const { t, i18n } = useTranslation("governance-ui");
	const language = i18n?.language;
	const navigate = useNavigate();
	const [open, setOpen] = useState(false);
	const [query, setQuery] = useState("");

	useEffect(() => {
		const handleKeyDown = (event: KeyboardEvent) => {
			if (event.key === "k" && (event.metaKey || event.ctrlKey)) {
				event.preventDefault();
				setOpen((prev) => !prev);
			}
		};
		window.addEventListener("keydown", handleKeyDown);
		return () => window.removeEventListener("keydown", handleKeyDown);
	}, []);

	useEffect(() => {
		const handleOpen = () => setOpen(true);
		window.addEventListener(MEMBER_COMMAND_PALETTE_OPEN_EVENT, handleOpen);
		return () => window.removeEventListener(MEMBER_COMMAND_PALETTE_OPEN_EVENT, handleOpen);
	}, []);

	useEffect(() => {
		if (!open) setQuery("");
	}, [open]);

	const sections = useMemo(() => resolveMemberNavSections((key) => t(key)), [t, language]);

	const entries = useMemo(() => {
		const navEntries = buildMemberSearchEntries(sections);
		const teamEntries = buildMemberTeamSearchEntries(
			teams,
			{
				groupTitle: t("users.memberPortal.nav.groups.teamsWorkspace"),
				roleLabel: (role) => t(`teams.role_${role}`, { defaultValue: role }),
				groupAliases: ["team workspaces", "团队工作台"],
			},
			navEntries.length,
		);
		return [...navEntries, ...teamEntries];
	}, [sections, teams, t, language]);

	const results = useMemo(() => searchMemberEntries(entries, query), [entries, query]);
	const groups = useMemo(() => groupMemberSearchEntries(results), [results]);

	const handleSelect = useCallback(
		(entry: MemberSearchEntry) => {
			navigate({ href: entry.href });
			setOpen(false);
		},
		[navigate],
	);

	return (
		<CommandDialog
			open={open}
			onOpenChange={setOpen}
			title={t("users.memberPortal.quickNav.title")}
			description={t("users.memberPortal.quickNav.description")}
			contentProps={{ "data-testid": "member-command-palette", className: "[&_[data-slot=command]]:p-0" }}
			commandProps={{ shouldFilter: false }}
		>
			<CommandInput
				value={query}
				onValueChange={setQuery}
				placeholder={t("users.memberPortal.quickNav.placeholder")}
				aria-label={t("users.memberPortal.quickNav.placeholder")}
				data-testid="member-command-palette-input"
			/>
			<CommandList data-testid="member-command-palette-list">
				<CommandEmpty data-testid="member-command-palette-empty">{t("users.memberPortal.quickNav.empty")}</CommandEmpty>
				{groups.map((group) => (
					<CommandGroup key={group.groupId} heading={group.groupTitle} data-testid={`member-command-palette-group-${group.groupId}`}>
						{group.entries.map((entry) => (
							<CommandItem
								key={entry.id}
								value={entry.id}
								onSelect={() => handleSelect(entry)}
								data-testid={entry.testId}
								data-member-entry-kind={entry.kind}
								data-member-nav-id={entry.itemId}
								data-member-href={entry.href}
								className="justify-between gap-2"
							>
								<span className="min-w-0 flex-1 truncate">{entry.title}</span>
								{entry.description ? <span className="text-muted-foreground ml-2 shrink-0 text-xs">{entry.description}</span> : null}
							</CommandItem>
						))}
					</CommandGroup>
				))}
			</CommandList>
			<div className="text-muted-foreground mt-auto border-t px-3 py-2 text-[11px]" data-testid="member-command-palette-footer">
				{t("users.memberPortal.quickNav.hint")}
			</div>
		</CommandDialog>
	);
}