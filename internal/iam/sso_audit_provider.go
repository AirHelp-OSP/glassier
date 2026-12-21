package iam

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/identitystore"
	"github.com/aws/aws-sdk-go-v2/service/ssoadmin"
	ssotypes "github.com/aws/aws-sdk-go-v2/service/ssoadmin/types"
	"glassier/internal/domain"
	"go.uber.org/zap"
)

type auditSSOAdminClient interface {
	ListPermissionSets(ctx context.Context, params *ssoadmin.ListPermissionSetsInput, optFns ...func(*ssoadmin.Options)) (*ssoadmin.ListPermissionSetsOutput, error)
	DescribePermissionSet(ctx context.Context, params *ssoadmin.DescribePermissionSetInput, optFns ...func(*ssoadmin.Options)) (*ssoadmin.DescribePermissionSetOutput, error)
	ListAccountsForProvisionedPermissionSet(ctx context.Context, params *ssoadmin.ListAccountsForProvisionedPermissionSetInput, optFns ...func(*ssoadmin.Options)) (*ssoadmin.ListAccountsForProvisionedPermissionSetOutput, error)
	ListAccountAssignments(ctx context.Context, params *ssoadmin.ListAccountAssignmentsInput, optFns ...func(*ssoadmin.Options)) (*ssoadmin.ListAccountAssignmentsOutput, error)
}

type auditIdentitystoreClient interface {
	DescribeUser(ctx context.Context, params *identitystore.DescribeUserInput, optFns ...func(*identitystore.Options)) (*identitystore.DescribeUserOutput, error)
}

type ssoAuditProvider struct {
	adminClient     auditSSOAdminClient
	idClient        auditIdentitystoreClient
	identityStoreID string
	ssoInstanceARN  string
	logger          *zap.Logger
}

func NewSSOAuditProvider(
	adminClient auditSSOAdminClient,
	idClient auditIdentitystoreClient,
	identityStoreID string,
	ssoInstanceARN string,
	logger *zap.Logger,
) AuditProvider {
	return &ssoAuditProvider{
		adminClient:     adminClient,
		idClient:        idClient,
		identityStoreID: identityStoreID,
		ssoInstanceARN:  ssoInstanceARN,
		logger:          logger,
	}
}

type permissionSetInfo struct {
	ARN  string
	Name string
}

func (p *ssoAuditProvider) ListDirectAssignments(ctx context.Context, progressFn AuditProgressFunc) (*domain.AuditResult, error) {
	p.logger.Info("starting direct assignment audit")

	// Step 1: List all permission sets
	permSets, err := p.listAllPermissionSets(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list permission sets: %w", err)
	}
	p.logger.Info("found permission sets", zap.Int("count", len(permSets)))

	// Step 2: For each permission set, find provisioned accounts
	type psAccountPair struct {
		PermissionSet permissionSetInfo
		AccountID     string
	}
	var pairs []psAccountPair
	for _, ps := range permSets {
		accounts, err := p.listAccountsForPermissionSet(ctx, ps.ARN)
		if err != nil {
			p.logger.Warn("failed to list accounts for permission set",
				zap.String("permission_set", ps.Name), zap.Error(err))
			continue
		}
		for _, acct := range accounts {
			pairs = append(pairs, psAccountPair{PermissionSet: ps, AccountID: acct})
		}
	}

	total := len(pairs)
	if total == 0 {
		progressFn(domain.AuditProgress{
			Phase: "complete", Current: 0, Total: 0,
			Message: "No provisioned permission sets found.", Percent: 100,
		})
		return &domain.AuditResult{
			ScannedAt: time.Now().Format(time.RFC3339),
		}, nil
	}

	// Step 3: Scan each (permission set, account) pair for direct USER assignments
	var directAssignments []domain.DirectAssignment
	userIDs := make(map[string]struct{})

	for i, pair := range pairs {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		percent := (i + 1) * 100 / total
		progressFn(domain.AuditProgress{
			Phase:   "scanning",
			Current: i + 1,
			Total:   total,
			Message: fmt.Sprintf("Scanning %s on account %s...", pair.PermissionSet.Name, pair.AccountID),
			Percent: percent,
		})

		assignments, err := p.listAccountAssignments(ctx, pair.PermissionSet.ARN, pair.AccountID)
		if err != nil {
			p.logger.Warn("failed to list assignments",
				zap.String("permission_set", pair.PermissionSet.Name),
				zap.String("account_id", pair.AccountID),
				zap.Error(err))
			continue
		}

		for _, a := range assignments {
			if a.PrincipalType == ssotypes.PrincipalTypeUser {
				principalID := aws.ToString(a.PrincipalId)
				userIDs[principalID] = struct{}{}
				directAssignments = append(directAssignments, domain.DirectAssignment{
					UserID:            principalID,
					PermissionSetARN:  pair.PermissionSet.ARN,
					PermissionSetName: pair.PermissionSet.Name,
					AccountID:         pair.AccountID,
				})
			}
		}
	}

	// Step 4: Resolve user details for all unique user IDs
	for i := range directAssignments {
		a := &directAssignments[i]
		name, email := p.resolveUser(ctx, a.UserID)
		a.UserDisplayName = name
		a.UserEmail = email
	}

	return &domain.AuditResult{
		Assignments: directAssignments,
		TotalUsers:  len(userIDs),
		ScannedAt:   time.Now().Format(time.RFC3339),
	}, nil
}

func (p *ssoAuditProvider) listAllPermissionSets(ctx context.Context) ([]permissionSetInfo, error) {
	var arns []string
	var nextToken *string
	for {
		out, err := p.adminClient.ListPermissionSets(ctx, &ssoadmin.ListPermissionSetsInput{
			InstanceArn: aws.String(p.ssoInstanceARN),
			NextToken:   nextToken,
		})
		if err != nil {
			return nil, err
		}
		arns = append(arns, out.PermissionSets...)
		if out.NextToken == nil {
			break
		}
		nextToken = out.NextToken
	}

	var result []permissionSetInfo
	for _, arn := range arns {
		out, err := p.adminClient.DescribePermissionSet(ctx, &ssoadmin.DescribePermissionSetInput{
			InstanceArn:      aws.String(p.ssoInstanceARN),
			PermissionSetArn: aws.String(arn),
		})
		if err != nil {
			p.logger.Warn("failed to describe permission set", zap.String("arn", arn), zap.Error(err))
			result = append(result, permissionSetInfo{ARN: arn, Name: shortPermissionSetID(arn)})
			continue
		}
		result = append(result, permissionSetInfo{
			ARN:  arn,
			Name: aws.ToString(out.PermissionSet.Name),
		})
	}
	return result, nil
}

func (p *ssoAuditProvider) listAccountsForPermissionSet(ctx context.Context, permissionSetARN string) ([]string, error) {
	var accounts []string
	var nextToken *string
	for {
		out, err := p.adminClient.ListAccountsForProvisionedPermissionSet(ctx, &ssoadmin.ListAccountsForProvisionedPermissionSetInput{
			InstanceArn:      aws.String(p.ssoInstanceARN),
			PermissionSetArn: aws.String(permissionSetARN),
			NextToken:        nextToken,
		})
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, out.AccountIds...)
		if out.NextToken == nil {
			break
		}
		nextToken = out.NextToken
	}
	return accounts, nil
}

func (p *ssoAuditProvider) listAccountAssignments(ctx context.Context, permissionSetARN, accountID string) ([]ssotypes.AccountAssignment, error) {
	var assignments []ssotypes.AccountAssignment
	var nextToken *string
	for {
		out, err := p.adminClient.ListAccountAssignments(ctx, &ssoadmin.ListAccountAssignmentsInput{
			InstanceArn:      aws.String(p.ssoInstanceARN),
			PermissionSetArn: aws.String(permissionSetARN),
			AccountId:        aws.String(accountID),
			NextToken:        nextToken,
		})
		if err != nil {
			return nil, err
		}
		assignments = append(assignments, out.AccountAssignments...)
		if out.NextToken == nil {
			break
		}
		nextToken = out.NextToken
	}
	return assignments, nil
}

func (p *ssoAuditProvider) resolveUser(ctx context.Context, userID string) (displayName, email string) {
	out, err := p.idClient.DescribeUser(ctx, &identitystore.DescribeUserInput{
		IdentityStoreId: aws.String(p.identityStoreID),
		UserId:          aws.String(userID),
	})
	if err != nil {
		p.logger.Warn("failed to describe user", zap.String("user_id", userID), zap.Error(err))
		return userID, ""
	}
	displayName = aws.ToString(out.DisplayName)
	for _, e := range out.Emails {
		if e.Value != nil {
			if e.Primary {
				return displayName, *e.Value
			}
			if email == "" {
				email = strings.TrimSpace(*e.Value)
			}
		}
	}
	return displayName, email
}

// shortPermissionSetID extracts the short ps-xxx ID from a full permission set ARN.
// e.g. "arn:aws:sso:::permissionSet/ssoins-xxx/ps-abc123" -> "ps-abc123".
func shortPermissionSetID(arn string) string {
	if idx := strings.LastIndex(arn, "/"); idx != -1 {
		return arn[idx+1:]
	}
	return arn
}
