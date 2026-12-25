import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { getErrorMessage, useUpdateUserMutation } from "@/lib/store";
import type { AdminUserView } from "@/lib/store/apis/usersApi";
import { AdminEditUserFormSchema, adminEditUserFormSchema } from "@/lib/types/schemas";
import { localizeSecurityErrorMessage } from "@/lib/utils/securityErrorMessages";
import { zodResolver } from "@hookform/resolvers/zod";
import { useEffect, useState } from "react";
import { Controller, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

const ROLE_OPTIONS: AdminUserView["role"][] = ["admin", "member"];

// EditUserSheet edits a governance user's display name and role through the
// existing PUT /api/governance/users/{id} endpoint. Email is shown read-only:
// the invitation-by-email contract depends on it never changing here.
export default function EditUserSheet({
	user,
	open,
	onOpenChange,
}: {
	user: AdminUserView | null;
	open: boolean;
	onOpenChange: (open: boolean) => void;
}) {
	const { t } = useTranslation("governance-ui");
	const [updateUser, { isLoading }] = useUpdateUserMutation();
	const [submitError, setSubmitError] = useState("");

	const {
		register,
		control,
		handleSubmit,
		reset,
		formState: { errors },
	} = useForm<AdminEditUserFormSchema>({
		resolver: zodResolver(adminEditUserFormSchema),
		defaultValues: { display_name: "", role: "member" },
	});

	useEffect(() => {
		if (!open || !user) return;
		setSubmitError("");
		reset({ display_name: user.display_name ?? "", role: user.role });
	}, [open, user?.id, user?.display_name, user?.role, reset]);

	const onSubmit = async (values: AdminEditUserFormSchema) => {
		if (!user) return;
		setSubmitError("");
		try {
			await updateUser({
				userID: user.id,
				body: { display_name: values.display_name.trim(), role: values.role },
			}).unwrap();
			toast.success(t("users.edit.success", { email: user.email }));
			onOpenChange(false);
		} catch (e) {
			setSubmitError(localizeSecurityErrorMessage(getErrorMessage(e), t));
		}
	};

	return (
		<Sheet open={open && !!user} onOpenChange={onOpenChange}>
			<SheetContent className="w-full sm:max-w-md" data-testid="users-edit-sheet">
				<SheetHeader>
					<SheetTitle>{t("users.edit.title")}</SheetTitle>
					<SheetDescription>{t("users.edit.description")}</SheetDescription>
				</SheetHeader>
				<form className="flex flex-1 flex-col gap-4 px-4 pb-4" onSubmit={handleSubmit(onSubmit)} noValidate>
					{submitError && (
						<div className="bg-destructive/10 text-destructive rounded-sm p-3 text-sm" data-testid="users-edit-submit-error">
							{submitError}
						</div>
					)}
					<div className="space-y-2">
						<Label htmlFor="users-edit-email">{t("users.edit.email")}</Label>
						<Input id="users-edit-email" type="email" value={user?.email ?? ""} readOnly disabled data-testid="users-edit-email" />
						<p className="text-muted-foreground text-xs">{t("users.edit.emailHint")}</p>
					</div>
					<div className="space-y-2">
						<Label htmlFor="users-edit-display-name">{t("users.edit.displayName")}</Label>
						<Input
							id="users-edit-display-name"
							type="text"
							placeholder={t("users.edit.displayNamePlaceholder")}
							autoComplete="off"
							aria-invalid={!!errors.display_name}
							{...register("display_name")}
							data-testid="users-edit-display-name"
						/>
						{errors.display_name && (
							<p className="text-destructive text-sm" data-testid="users-edit-display-name-error">
								{errors.display_name.message}
							</p>
						)}
					</div>
					<div className="space-y-2">
						<Label htmlFor="users-edit-role">{t("users.edit.role")}</Label>
						<Controller
							control={control}
							name="role"
							render={({ field }) => (
								<Select value={field.value} onValueChange={field.onChange}>
									<SelectTrigger id="users-edit-role" className="w-full" data-testid="users-edit-role">
										<SelectValue placeholder={t("users.edit.rolePlaceholder")} />
									</SelectTrigger>
									<SelectContent>
										{ROLE_OPTIONS.map((role) => (
											<SelectItem key={role} value={role} data-testid={`users-edit-role-${role}`}>
												{t(`users.role_${role}`)}
											</SelectItem>
										))}
									</SelectContent>
								</Select>
							)}
						/>
						{errors.role && (
							<p className="text-destructive text-sm" data-testid="users-edit-role-error">
								{errors.role.message}
							</p>
						)}
					</div>
					<SheetFooter className="px-0 pb-0">
						<Button type="button" variant="outline" onClick={() => onOpenChange(false)} data-testid="users-edit-cancel">
							{t("users.edit.cancel")}
						</Button>
						<Button type="submit" isLoading={isLoading} disabled={isLoading} data-testid="users-edit-submit">
							{isLoading ? t("users.edit.saving") : t("users.edit.save")}
						</Button>
					</SheetFooter>
				</form>
			</SheetContent>
		</Sheet>
	);
}