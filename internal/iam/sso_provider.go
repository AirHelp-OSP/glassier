package iam

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/identitystore"
	"github.com/aws/aws-sdk-go-v2/service/identitystore/document"
	idtypes "github.com/aws/aws-sdk-go-v2/service/identitystore/types"
	"github.com/aws/aws-sdk-go-v2/service/ssoadmin"
	ssotypes "github.com/aws/aws-sdk-go-v2/service/ssoadmin/types"
	"go.uber.org/zap"
)

type identitystoreClient interface {
	GetUserId(ctx context.Context, params *identitystore.GetUserIdInput, optFns ...func(*identitystore.Options)) (*identitystore.GetUserIdOutput, error)
	GetGroupId(ctx context.Context, params *identitystore.GetGroupIdInput, optFns ...func(*identitystore.Options)) (*identitystore.GetGroupIdOutput, error)
	ListGroupMemberships(ctx context.Context, params *identitystore.ListGroupMembershipsInput, optFns ...func(*identitystore.Options)) (*identitystore.ListGroupMembershipsOutput, error)
	ListUsers(ctx context.Context, params *identitystore.ListUsersInput, optFns ...func(*identitystore.Options)) (*identitystore.ListUsersOutput, error)
	DescribeUser(ctx context.Context, params *identitystore.DescribeUserInput, optFns ...func(*identitystore.Options)) (*identitystore.DescribeUserOutput, error)
}

type ssoAdminClient interface {
	CreateAccountAssignment(ctx context.Context, params *ssoadmin.CreateAccountAssignmentInput, optFns ...func(*ssoadmin.Options)) (*ssoadmin.CreateAccountAssignmentOutput, error)
	DeleteAccountAssignment(ctx context.Context, params *ssoadmin.DeleteAccountAssignmentInput, optFns ...func(*ssoadmin.Options)) (*ssoadmin.DeleteAccountAssignmentOutput, error)
	DescribeAccountAssignmentCreationStatus(ctx context.Context, params *ssoadmin.DescribeAccountAssignmentCreationStatusInput, optFns ...func(*ssoadmin.Options)) (*ssoadmin.DescribeAccountAssignmentCreationStatusOutput, error)
	DescribeAccountAssignmentDeletionStatus(ctx context.Context, params *ssoadmin.DescribeAccountAssignmentDeletionStatusInput, optFns ...func(*ssoadmin.Options)) (*ssoadmin.DescribeAccountAssignmentDeletionStatusOutput, error)
}

type ssoProvider struct {
	idClient        identitystoreClient
	adminClient     ssoAdminClient
	identityStoreID string
	ssoInstanceARN  string
	logger          *zap.Logger
}

func NewSSOProvider(
	idClient identitystoreClient,
	adminClient ssoAdminClient,
	identityStoreID string,
	ssoInstanceARN string,
	logger *zap.Logger,
) Provider {
	return &ssoProvider{
		idClient:        idClient,
		adminClient:     adminClient,
		identityStoreID: identityStoreID,
		ssoInstanceARN:  ssoInstanceARN,
		logger:          logger,
	}
}

func (p *ssoProvider) GrantAccess(ctx context.Context, params GrantParams) (*GrantResult, error) {
	p.logger.Info("granting permission set access",
		zap.String("user_email", params.UserEmail),
		zap.String("permission_set_arn", params.PermissionSetARN),
		zap.String("account_id", params.AccountID),
		zap.String("request_id", params.RequestID),
	)

	userID, err := p.lookupUserByEmail(ctx, params.UserEmail)
	if err != nil {
		return nil, err
	}

	createOut, err := p.adminClient.CreateAccountAssignment(ctx, &ssoadmin.CreateAccountAssignmentInput{
		InstanceArn:      aws.String(p.ssoInstanceARN),
		PermissionSetArn: aws.String(params.PermissionSetARN),
		PrincipalId:      aws.String(userID),
		PrincipalType:    ssotypes.PrincipalTypeUser,
		TargetId:         aws.String(params.AccountID),
		TargetType:       ssotypes.TargetTypeAwsAccount,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create account assignment: %w", err)
	}

	if err := p.waitForCreation(ctx, createOut.AccountAssignmentCreationStatus); err != nil {
		return nil, err
	}

	p.logger.Info("permission set access granted",
		zap.String("principal_id", userID),
		zap.String("permission_set_arn", params.PermissionSetARN),
		zap.String("account_id", params.AccountID),
	)

	return &GrantResult{
		PermissionSetARN: params.PermissionSetARN,
		PrincipalID:      userID,
		AccountID:        params.AccountID,
	}, nil
}

func (p *ssoProvider) RevokeAccess(ctx context.Context, params RevokeParams) error {
	p.logger.Info("revoking permission set access",
		zap.String("principal_id", params.PrincipalID),
		zap.String("permission_set_arn", params.PermissionSetARN),
		zap.String("account_id", params.AccountID),
	)

	deleteOut, err := p.adminClient.DeleteAccountAssignment(ctx, &ssoadmin.DeleteAccountAssignmentInput{
		InstanceArn:      aws.String(p.ssoInstanceARN),
		PermissionSetArn: aws.String(params.PermissionSetARN),
		PrincipalId:      aws.String(params.PrincipalID),
		PrincipalType:    ssotypes.PrincipalTypeUser,
		TargetId:         aws.String(params.AccountID),
		TargetType:       ssotypes.TargetTypeAwsAccount,
	})
	if err != nil {
		return fmt.Errorf("failed to delete account assignment: %w", err)
	}

	if err := p.waitForDeletion(ctx, deleteOut.AccountAssignmentDeletionStatus); err != nil {
		return err
	}

	p.logger.Info("permission set access revoked",
		zap.String("principal_id", params.PrincipalID),
		zap.String("permission_set_arn", params.PermissionSetARN),
	)
	return nil
}

func (p *ssoProvider) IsGroupMember(ctx context.Context, userEmail, groupName string) (bool, error) {
	userID, err := p.lookupUserByEmail(ctx, userEmail)
	if err != nil {
		return false, err
	}

	groupID, err := p.lookupGroupByName(ctx, groupName)
	if err != nil {
		return false, err
	}

	paginator := identitystore.NewListGroupMembershipsPaginator(p.idClient, &identitystore.ListGroupMembershipsInput{
		IdentityStoreId: aws.String(p.identityStoreID),
		GroupId:         aws.String(groupID),
	})
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return false, fmt.Errorf("failed to list group memberships: %w", err)
		}
		for _, m := range page.GroupMemberships {
			if member, ok := m.MemberId.(*idtypes.MemberIdMemberUserId); ok && member.Value == userID {
				return true, nil
			}
		}
	}

	return false, nil
}

// ListGroupMemberEmails returns the primary email of every user directly in the group.
func (p *ssoProvider) ListGroupMemberEmails(ctx context.Context, groupName string) ([]string, error) {
	groupID, err := p.lookupGroupByName(ctx, groupName)
	if err != nil {
		return nil, err
	}

	var emails []string
	paginator := identitystore.NewListGroupMembershipsPaginator(p.idClient, &identitystore.ListGroupMembershipsInput{
		IdentityStoreId: aws.String(p.identityStoreID),
		GroupId:         aws.String(groupID),
	})
	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to list group memberships: %w", err)
		}
		for _, m := range page.GroupMemberships {
			member, ok := m.MemberId.(*idtypes.MemberIdMemberUserId)
			if !ok {
				continue
			}
			user, err := p.idClient.DescribeUser(ctx, &identitystore.DescribeUserInput{
				IdentityStoreId: aws.String(p.identityStoreID),
				UserId:          aws.String(member.Value),
			})
			if err != nil {
				return nil, fmt.Errorf("failed to describe group member %s: %w", member.Value, err)
			}
			if email := primaryEmail(user.Emails); email != "" {
				emails = append(emails, email)
			}
		}
	}
	return emails, nil
}

func primaryEmail(emails []idtypes.Email) string {
	for _, e := range emails {
		if e.Primary && e.Value != nil {
			return *e.Value
		}
	}
	if len(emails) > 0 && emails[0].Value != nil {
		return *emails[0].Value
	}
	return ""
}

const assignmentPollInterval = 2 * time.Second

func (p *ssoProvider) waitForCreation(ctx context.Context, status *ssotypes.AccountAssignmentOperationStatus) error {
	if status == nil {
		return nil
	}
	requestID := aws.ToString(status.RequestId)
	for status.Status == ssotypes.StatusValuesInProgress {
		p.logger.Debug("account assignment creation in progress, polling",
			zap.String("request_id", requestID),
		)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(assignmentPollInterval):
		}
		out, err := p.adminClient.DescribeAccountAssignmentCreationStatus(ctx, &ssoadmin.DescribeAccountAssignmentCreationStatusInput{
			InstanceArn:                        aws.String(p.ssoInstanceARN),
			AccountAssignmentCreationRequestId: aws.String(requestID),
		})
		if err != nil {
			return fmt.Errorf("failed to check account assignment creation status: %w", err)
		}
		status = out.AccountAssignmentCreationStatus
	}
	if status.Status == ssotypes.StatusValuesFailed {
		return fmt.Errorf("account assignment creation failed: %s", aws.ToString(status.FailureReason))
	}
	return nil
}

func (p *ssoProvider) waitForDeletion(ctx context.Context, status *ssotypes.AccountAssignmentOperationStatus) error {
	if status == nil {
		return nil
	}
	requestID := aws.ToString(status.RequestId)
	for status.Status == ssotypes.StatusValuesInProgress {
		p.logger.Debug("account assignment deletion in progress, polling",
			zap.String("request_id", requestID),
		)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(assignmentPollInterval):
		}
		out, err := p.adminClient.DescribeAccountAssignmentDeletionStatus(ctx, &ssoadmin.DescribeAccountAssignmentDeletionStatusInput{
			InstanceArn:                        aws.String(p.ssoInstanceARN),
			AccountAssignmentDeletionRequestId: aws.String(requestID),
		})
		if err != nil {
			return fmt.Errorf("failed to check account assignment deletion status: %w", err)
		}
		status = out.AccountAssignmentDeletionStatus
	}
	if status.Status == ssotypes.StatusValuesFailed {
		reason := aws.ToString(status.FailureReason)
		if strings.Contains(reason, "EntitlementItem doesn't exist") {
			p.logger.Warn("permission set assignment already deleted, returning ErrAssignmentNotFound for caller to handle",
				zap.String("request_id", requestID),
				zap.String("failure_reason", reason),
			)
			return ErrAssignmentNotFound
		}
		return fmt.Errorf("account assignment deletion failed: %s", reason)
	}
	return nil
}

func (p *ssoProvider) lookupUserByEmail(ctx context.Context, email string) (string, error) {
	// Try direct lookup by emails.value first (fast path).
	out, err := p.idClient.GetUserId(ctx, &identitystore.GetUserIdInput{
		IdentityStoreId: aws.String(p.identityStoreID),
		AlternateIdentifier: &idtypes.AlternateIdentifierMemberUniqueAttribute{
			Value: idtypes.UniqueAttribute{
				AttributePath:  aws.String("emails.value"),
				AttributeValue: document.NewLazyDocument(email),
			},
		},
	})
	if err == nil {
		return aws.ToString(out.UserId), nil
	}

	p.logger.Debug("GetUserId by emails.value failed, falling back to ListUsers",
		zap.String("email", email),
		zap.Error(err),
	)

	// Fallback: paginate through ListUsers and match by email.
	var nextToken *string
	for {
		page, listErr := p.idClient.ListUsers(ctx, &identitystore.ListUsersInput{
			IdentityStoreId: aws.String(p.identityStoreID),
			NextToken:       nextToken,
		})
		if listErr != nil {
			return "", fmt.Errorf("user not found in Identity Store: %s: %w", email, listErr)
		}

		for _, user := range page.Users {
			for _, e := range user.Emails {
				if e.Value != nil && strings.EqualFold(*e.Value, email) {
					return aws.ToString(user.UserId), nil
				}
			}
		}

		if page.NextToken == nil {
			break
		}
		nextToken = page.NextToken
	}

	return "", fmt.Errorf("user not found in Identity Store: %s", email)
}

// LookupUserByEmail resolves an AWS Identity Store user ID from an email address.
func LookupUserByEmail(ctx context.Context, client *identitystore.Client, identityStoreID, email string) (string, error) {
	p := &ssoProvider{
		idClient:        client,
		identityStoreID: identityStoreID,
		logger:          zap.NewNop(),
	}
	return p.lookupUserByEmail(ctx, email)
}

func (p *ssoProvider) lookupGroupByName(ctx context.Context, groupName string) (string, error) {
	out, err := p.idClient.GetGroupId(ctx, &identitystore.GetGroupIdInput{
		IdentityStoreId: aws.String(p.identityStoreID),
		AlternateIdentifier: &idtypes.AlternateIdentifierMemberUniqueAttribute{
			Value: idtypes.UniqueAttribute{
				AttributePath:  aws.String("DisplayName"),
				AttributeValue: document.NewLazyDocument(groupName),
			},
		},
	})
	if err != nil {
		return "", fmt.Errorf("group not found in Identity Store: %s: %w", groupName, err)
	}

	return aws.ToString(out.GroupId), nil
}
