package iam

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	orgtypes "github.com/aws/aws-sdk-go-v2/service/organizations"
	"github.com/aws/aws-sdk-go-v2/service/ssoadmin"
	"go.uber.org/zap"
)

type organizationsClient interface {
	ListAccounts(ctx context.Context, params *orgtypes.ListAccountsInput, optFns ...func(*orgtypes.Options)) (*orgtypes.ListAccountsOutput, error)
}

type ssoResolver struct {
	orgClient      organizationsClient
	adminClient    auditSSOAdminClient
	ssoInstanceARN string
	logger         *zap.Logger
}

// NewSSOResolver creates a Resolver backed by AWS Organizations (for account
// name resolution) and SSO Admin (for permission set name resolution).
func NewSSOResolver(
	orgClient organizationsClient,
	adminClient auditSSOAdminClient,
	ssoInstanceARN string,
	logger *zap.Logger,
) Resolver {
	return &ssoResolver{
		orgClient:      orgClient,
		adminClient:    adminClient,
		ssoInstanceARN: ssoInstanceARN,
		logger:         logger,
	}
}

func (r *ssoResolver) ResolveAccountName(ctx context.Context, name string) (string, error) {
	r.logger.Debug("resolving account name", zap.String("name", name))

	var nextToken *string
	for {
		out, err := r.orgClient.ListAccounts(ctx, &orgtypes.ListAccountsInput{
			NextToken: nextToken,
		})
		if err != nil {
			return "", fmt.Errorf("failed to list AWS accounts: %w", err)
		}

		for _, acct := range out.Accounts {
			if aws.ToString(acct.Name) == name {
				id := aws.ToString(acct.Id)
				r.logger.Info("resolved account name",
					zap.String("name", name),
					zap.String("account_id", id),
				)
				return id, nil
			}
		}

		if out.NextToken == nil {
			break
		}
		nextToken = out.NextToken
	}

	return "", fmt.Errorf("%w: %q", ErrAccountNotFound, name)
}

func (r *ssoResolver) ResolvePermissionSetName(ctx context.Context, name string) (string, error) {
	r.logger.Debug("resolving permission set name", zap.String("name", name))

	var nextToken *string
	for {
		out, err := r.adminClient.ListPermissionSets(ctx, &ssoadmin.ListPermissionSetsInput{
			InstanceArn: aws.String(r.ssoInstanceARN),
			NextToken:   nextToken,
		})
		if err != nil {
			return "", fmt.Errorf("failed to list permission sets: %w", err)
		}

		for _, arn := range out.PermissionSets {
			desc, err := r.adminClient.DescribePermissionSet(ctx, &ssoadmin.DescribePermissionSetInput{
				InstanceArn:      aws.String(r.ssoInstanceARN),
				PermissionSetArn: aws.String(arn),
			})
			if err != nil {
				return "", fmt.Errorf("failed to describe permission set %q: %w", arn, err)
			}
			if aws.ToString(desc.PermissionSet.Name) == name {
				r.logger.Info("resolved permission set name",
					zap.String("name", name),
					zap.String("arn", arn),
				)
				return arn, nil
			}
		}

		if out.NextToken == nil {
			break
		}
		nextToken = out.NextToken
	}

	return "", fmt.Errorf("%w: %q", ErrPermissionSetNotFound, name)
}
