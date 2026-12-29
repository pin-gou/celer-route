import {
	AlertDialog,
	AlertDialogAction,
	AlertDialogCancel,
	AlertDialogContent,
	AlertDialogDescription,
	AlertDialogFooter,
	AlertDialogHeader,
	AlertDialogTitle,
} from "@/components/ui/alertDialog";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useGetCustomersQuery } from "@/lib/store";
import type { Team } from "@/lib/types/governance";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

// Shared create/edit form. Customer assignment is optional: the backend
// treats customer_id "" on update as "clear the customer" (governance.go
// updateTeam), so the empty Select value maps to omitting it on create
// and clearing it on edit.
export function TeamFormDialog({
	open,
	onOpenChange,
	team,
	onSubmit,
	isSubmitting,
}: {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	team: Team | null;
	onSubmit: (data: { name: string; customer_id: string }) => void;
	isSubmitting: boolean;
}) {
	const { t } = useTranslation("governance-ui");
	const [name, setName] = useState("");
	const [customerId, setCustomerId] = useState("");

	useEffect(() => {
		if (open) {
			setName(team?.name ?? "");
			setCustomerId(team?.customer_id ?? "");
		}
	}, [open, team]);

	const { data: customersData } = useGetCustomersQuery({ limit: 100 }, { skip: !open });
	const customers = customersData?.customers ?? [];

	const canSubmit = name.trim().length > 0 && !isSubmitting;

	return (
		<Dialog open={open} onOpenChange={onOpenChange}>
			<DialogContent data-testid="teams-form-dialog">
				<DialogHeader>
					<DialogTitle>{team ? t("teams.editTitle") : t("teams.createTitle")}</DialogTitle>
					<DialogDescription>{team ? t("teams.editDesc") : t("teams.createDesc")}</DialogDescription>
				</DialogHeader>
				<div className="space-y-4">
					<div className="space-y-2">
						<Label htmlFor="teams-form-name">{t("teams.nameLabel")}</Label>
						<Input
							id="teams-form-name"
							value={name}
							onChange={(e) => setName(e.target.value)}
							placeholder={t("teams.namePlaceholder")}
							data-testid="teams-form-name"
							autoFocus
						/>
					</div>
					<div className="space-y-2">
						<Label htmlFor="teams-form-customer">{t("teams.customerLabel")}</Label>
						<Select value={customerId} onValueChange={setCustomerId}>
							<SelectTrigger id="teams-form-customer" className="w-full" data-testid="teams-form-customer">
								<SelectValue placeholder={t("teams.noCustomer")} />
							</SelectTrigger>
							<SelectContent>
								<SelectItem value="">{t("teams.noCustomer")}</SelectItem>
								{customers.map((c) => (
									<SelectItem key={c.id} value={c.id}>
										{c.name}
									</SelectItem>
								))}
							</SelectContent>
						</Select>
					</div>
				</div>
				<DialogFooter>
					<Button type="button" variant="outline" onClick={() => onOpenChange(false)} data-testid="teams-form-cancel">
						{t("teams.cancel")}
					</Button>
					<Button
						type="button"
						disabled={!canSubmit}
						isLoading={isSubmitting}
						onClick={() => onSubmit({ name: name.trim(), customer_id: customerId })}
						data-testid="teams-form-submit"
					>
						{t("teams.save")}
					</Button>
				</DialogFooter>
			</DialogContent>
		</Dialog>
	);
}

export function TeamDeleteConfirmDialog({
	open,
	onOpenChange,
	team,
	onConfirm,
	isSubmitting,
}: {
	open: boolean;
	onOpenChange: (open: boolean) => void;
	team: Team | null;
	onConfirm: () => void;
	isSubmitting?: boolean;
}) {
	const { t } = useTranslation("governance-ui");

	return (
		<AlertDialog open={open} onOpenChange={onOpenChange}>
			<AlertDialogContent data-testid="teams-delete-dialog">
				<AlertDialogHeader>
					<AlertDialogTitle>{t("teams.deleteConfirmTitle")}</AlertDialogTitle>
					<AlertDialogDescription>{t("teams.deleteConfirmDesc", { name: team?.name })}</AlertDialogDescription>
				</AlertDialogHeader>
				<AlertDialogFooter>
					<AlertDialogCancel>{t("teams.cancel")}</AlertDialogCancel>
					<AlertDialogAction onClick={onConfirm} disabled={isSubmitting} data-testid="teams-delete-confirm">
						{t("teams.confirmDelete")}
					</AlertDialogAction>
				</AlertDialogFooter>
			</AlertDialogContent>
		</AlertDialog>
	);
}