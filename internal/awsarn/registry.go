// Package awsarn resolves AWS ARNs to the AWS CLI commands and Terraform
// resource types needed to fetch and render their configuration as HCL.
package awsarn

// ARNSpec describes how to fetch and render Terraform HCL for a resource
// identified by an AWS ARN.
type ARNSpec struct {
	// CLIArgs are the AWS CLI subcommand arguments, e.g. ["dynamodb", "describe-table"].
	CLIArgs []string
	// IDFlag is the CLI flag used to pass the resource identifier.
	IDFlag string
	// ResponseKey is an optional JMESPath expression passed to --query to unwrap
	// the CLI response, e.g. "Table" or "Subnets[0]".
	ResponseKey string
	// InjectField is the JSON key under which the resource identifier is injected
	// into the fetched response. Used when the API does not return the identifier
	// in the response body (path-parameter APIs). Empty means no injection.
	InjectField string
	// UseLastIDSegment strips everything up to and including the last '/' in the
	// ResourceID before passing it to the CLI. Used for ARNs with compound
	// resource paths like organizations account/o-ghabbwmgsq/079368033346 where
	// the API only wants the final segment.
	UseLastIDSegment bool
	// SecondaryFetches are additional AWS CLI calls whose responses are merged
	// into the primary result. Used when a resource's full config spans multiple
	// API endpoints (e.g. S3 bucket + tagging API).
	SecondaryFetches []SecondaryFetch
	// ResourceTypes lists the Terraform resource types to render from this response.
	// Multiple entries are used when one API response maps to several TF resources.
	ResourceTypes []string
}

// SecondaryFetch describes an additional AWS CLI call to merge into the primary
// fetch result. All flags are passed the same resource identifier as the primary.
type SecondaryFetch struct {
	CLIArgs     []string
	IDFlag      string
	ResponseKey string
	// Optional silently skips this fetch on error (e.g. a bucket has no tags).
	Optional bool
}

// Registry maps "service/resource-type" (derived from the ARN) to an ARNSpec.
// For ARNs whose resource portion has no type prefix (e.g. S3, SNS), the key
// is just the service name.
var Registry = map[string]ARNSpec{

	// ── DynamoDB ──────────────────────────────────────────────────────────────
	"dynamodb/table": {
		CLIArgs:       []string{"dynamodb", "describe-table"},
		IDFlag:        "--table-name",
		ResponseKey:   "Table",
		ResourceTypes: []string{"aws_dynamodb_table"},
	},

	// ── EC2 ───────────────────────────────────────────────────────────────────
	"ec2/subnet": {
		CLIArgs:       []string{"ec2", "describe-subnets"},
		IDFlag:        "--subnet-ids",
		ResponseKey:   "Subnets[0]",
		ResourceTypes: []string{"aws_subnet"},
	},
	"ec2/instance": {
		CLIArgs:       []string{"ec2", "describe-instances"},
		IDFlag:        "--instance-ids",
		ResponseKey:   "Reservations[0].Instances[0]",
		ResourceTypes: []string{"aws_instance"},
	},
	"ec2/vpc": {
		CLIArgs:       []string{"ec2", "describe-vpcs"},
		IDFlag:        "--vpc-ids",
		ResponseKey:   "Vpcs[0]",
		ResourceTypes: []string{"aws_vpc"},
	},
	"ec2/security-group": {
		CLIArgs:       []string{"ec2", "describe-security-groups"},
		IDFlag:        "--group-ids",
		ResponseKey:   "SecurityGroups[0]",
		ResourceTypes: []string{"aws_security_group"},
	},
	"ec2/internet-gateway": {
		CLIArgs:       []string{"ec2", "describe-internet-gateways"},
		IDFlag:        "--internet-gateway-ids",
		ResponseKey:   "InternetGateways[0]",
		ResourceTypes: []string{"aws_internet_gateway"},
	},
	"ec2/route-table": {
		CLIArgs:       []string{"ec2", "describe-route-tables"},
		IDFlag:        "--route-table-ids",
		ResponseKey:   "RouteTables[0]",
		ResourceTypes: []string{"aws_route_table"},
	},
	"ec2/network-interface": {
		CLIArgs:       []string{"ec2", "describe-network-interfaces"},
		IDFlag:        "--network-interface-ids",
		ResponseKey:   "NetworkInterfaces[0]",
		ResourceTypes: []string{"aws_network_interface"},
	},

	// ── SES / SESv2 ───────────────────────────────────────────────────────────
	// The SESv2 get-email-identity response covers three separate TF resources.
	// The identity string is a path parameter and is not in the response body,
	// so it is injected as EmailIdentity before mapping.
	"ses/identity": {
		CLIArgs:     []string{"sesv2", "get-email-identity"},
		IDFlag:      "--email-identity",
		InjectField: "EmailIdentity",
		ResourceTypes: []string{
			"aws_sesv2_email_identity",
			"aws_sesv2_email_identity_feedback_attributes",
			"aws_sesv2_email_identity_mail_from_attributes",
		},
	},

	// ── KMS ───────────────────────────────────────────────────────────────────
	"kms/key": {
		CLIArgs:     []string{"kms", "describe-key"},
		IDFlag:      "--key-id",
		ResponseKey: "KeyMetadata",
		SecondaryFetches: []SecondaryFetch{
			{
				CLIArgs: []string{"kms", "get-key-rotation-status"},
				IDFlag:  "--key-id",
			},
		},
		ResourceTypes: []string{"aws_kms_key"},
	},

	// ── Lambda ────────────────────────────────────────────────────────────────
	// Lambda ARNs use ':' as the resource separator:
	//   arn:aws:lambda:us-east-1:123456789012:function:my-function
	"lambda/function": {
		CLIArgs:       []string{"lambda", "get-function-configuration"},
		IDFlag:        "--function-name",
		ResourceTypes: []string{"aws_lambda_function"},
	},

	// ── S3 ────────────────────────────────────────────────────────────────────
	// S3 ARNs have no resource-type prefix: arn:aws:s3:::bucket-name
	// The bucket name is a path parameter not echoed in responses, so it is
	// injected as "Bucket". Tags live at a separate endpoint and are optional
	// (buckets without tags would otherwise 404).
	"s3": {
		CLIArgs:     []string{"s3api", "get-bucket-location"},
		IDFlag:      "--bucket",
		InjectField: "Bucket",
		SecondaryFetches: []SecondaryFetch{
			{
				CLIArgs:  []string{"s3api", "get-bucket-tagging"},
				IDFlag:   "--bucket",
				Optional: true,
			},
		},
		ResourceTypes: []string{"aws_s3_bucket"},
	},

	// ── SNS ───────────────────────────────────────────────────────────────────
	// SNS ARNs have no resource-type prefix:
	//   arn:aws:sns:us-east-1:123456789012:my-topic
	// The topic ARN is a path parameter and not in the response, so it is
	// injected so the mapper can produce the required "arn" attribute.
	"sns": {
		CLIArgs:       []string{"sns", "get-topic-attributes"},
		IDFlag:        "--topic-arn",
		InjectField:   "TopicArn",
		ResourceTypes: []string{"aws_sns_topic"},
	},

	// ── Organizations ─────────────────────────────────────────────────────────
	// Account ARNs carry a compound resource ID: account/org-id/account-id.
	// The API only accepts the account ID (last segment), so UseLastIDSegment
	// strips the org-id prefix before the CLI call.
	"organizations/account": {
		CLIArgs:          []string{"organizations", "describe-account"},
		IDFlag:           "--account-id",
		ResponseKey:      "Account",
		UseLastIDSegment: true,
		SecondaryFetches: []SecondaryFetch{
			{
				CLIArgs:  []string{"organizations", "list-tags-for-resource"},
				IDFlag:   "--resource-id",
				Optional: true,
			},
		},
		ResourceTypes: []string{"aws_organizations_account"},
	},

	// ── IAM ───────────────────────────────────────────────────────────────────
	"iam/role": {
		CLIArgs:       []string{"iam", "get-role"},
		IDFlag:        "--role-name",
		ResponseKey:   "Role",
		ResourceTypes: []string{"aws_iam_role"},
	},
	"iam/policy": {
		CLIArgs:       []string{"iam", "get-policy"},
		IDFlag:        "--policy-arn",
		ResponseKey:   "Policy",
		ResourceTypes: []string{"aws_iam_policy"},
	},
	"iam/user": {
		CLIArgs:       []string{"iam", "get-user"},
		IDFlag:        "--user-name",
		ResponseKey:   "User",
		ResourceTypes: []string{"aws_iam_user"},
	},
}
