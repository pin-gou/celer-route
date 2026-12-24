import InvitationAcceptView from "./views/invitationAcceptView";

export default function InviteAcceptPage({ token }: { token: string }) {
	return <InvitationAcceptView token={token} />;
}