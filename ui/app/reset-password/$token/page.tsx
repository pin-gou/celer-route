import ResetPasswordView from "./views/resetPasswordView";

export default function ResetPasswordPage({ token }: { token: string }) {
	return <ResetPasswordView token={token} />;
}