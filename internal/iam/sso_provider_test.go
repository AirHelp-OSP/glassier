package iam_test

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/identitystore"
	idtypes "github.com/aws/aws-sdk-go-v2/service/identitystore/types"
	"github.com/aws/aws-sdk-go-v2/service/ssoadmin"
	ssotypes "github.com/aws/aws-sdk-go-v2/service/ssoadmin/types"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"glassier/internal/iam"
	"go.uber.org/zap/zaptest"
)

type mockIdentitystoreClient struct {
	getUserIdFunc            func(ctx context.Context, params *identitystore.GetUserIdInput, optFns ...func(*identitystore.Options)) (*identitystore.GetUserIdOutput, error)
	getGroupIdFunc           func(ctx context.Context, params *identitystore.GetGroupIdInput, optFns ...func(*identitystore.Options)) (*identitystore.GetGroupIdOutput, error)
	listGroupMembershipsFunc func(ctx context.Context, params *identitystore.ListGroupMembershipsInput, optFns ...func(*identitystore.Options)) (*identitystore.ListGroupMembershipsOutput, error)
	listUsersFunc            func(ctx context.Context, params *identitystore.ListUsersInput, optFns ...func(*identitystore.Options)) (*identitystore.ListUsersOutput, error)
	describeUserFunc         func(ctx context.Context, params *identitystore.DescribeUserInput, optFns ...func(*identitystore.Options)) (*identitystore.DescribeUserOutput, error)
}

func (m *mockIdentitystoreClient) DescribeUser(ctx context.Context, params *identitystore.DescribeUserInput, optFns ...func(*identitystore.Options)) (*identitystore.DescribeUserOutput, error) {
	return m.describeUserFunc(ctx, params, optFns...)
}

func (m *mockIdentitystoreClient) GetUserId(ctx context.Context, params *identitystore.GetUserIdInput, optFns ...func(*identitystore.Options)) (*identitystore.GetUserIdOutput, error) {
	return m.getUserIdFunc(ctx, params, optFns...)
}

func (m *mockIdentitystoreClient) GetGroupId(ctx context.Context, params *identitystore.GetGroupIdInput, optFns ...func(*identitystore.Options)) (*identitystore.GetGroupIdOutput, error) {
	return m.getGroupIdFunc(ctx, params, optFns...)
}

func (m *mockIdentitystoreClient) ListGroupMemberships(ctx context.Context, params *identitystore.ListGroupMembershipsInput, optFns ...func(*identitystore.Options)) (*identitystore.ListGroupMembershipsOutput, error) {
	return m.listGroupMembershipsFunc(ctx, params, optFns...)
}

func (m *mockIdentitystoreClient) ListUsers(ctx context.Context, params *identitystore.ListUsersInput, optFns ...func(*identitystore.Options)) (*identitystore.ListUsersOutput, error) {
	if m.listUsersFunc != nil {
		return m.listUsersFunc(ctx, params, optFns...)
	}
	return &identitystore.ListUsersOutput{}, nil
}

type mockSSOAdminClient struct {
	createAccountAssignmentFunc                 func(ctx context.Context, params *ssoadmin.CreateAccountAssignmentInput, optFns ...func(*ssoadmin.Options)) (*ssoadmin.CreateAccountAssignmentOutput, error)
	deleteAccountAssignmentFunc                 func(ctx context.Context, params *ssoadmin.DeleteAccountAssignmentInput, optFns ...func(*ssoadmin.Options)) (*ssoadmin.DeleteAccountAssignmentOutput, error)
	describeAccountAssignmentCreationStatusFunc func(ctx context.Context, params *ssoadmin.DescribeAccountAssignmentCreationStatusInput, optFns ...func(*ssoadmin.Options)) (*ssoadmin.DescribeAccountAssignmentCreationStatusOutput, error)
	describeAccountAssignmentDeletionStatusFunc func(ctx context.Context, params *ssoadmin.DescribeAccountAssignmentDeletionStatusInput, optFns ...func(*ssoadmin.Options)) (*ssoadmin.DescribeAccountAssignmentDeletionStatusOutput, error)
}

func (m *mockSSOAdminClient) CreateAccountAssignment(ctx context.Context, params *ssoadmin.CreateAccountAssignmentInput, optFns ...func(*ssoadmin.Options)) (*ssoadmin.CreateAccountAssignmentOutput, error) {
	return m.createAccountAssignmentFunc(ctx, params, optFns...)
}

func (m *mockSSOAdminClient) DeleteAccountAssignment(ctx context.Context, params *ssoadmin.DeleteAccountAssignmentInput, optFns ...func(*ssoadmin.Options)) (*ssoadmin.DeleteAccountAssignmentOutput, error) {
	return m.deleteAccountAssignmentFunc(ctx, params, optFns...)
}

func (m *mockSSOAdminClient) DescribeAccountAssignmentCreationStatus(ctx context.Context, params *ssoadmin.DescribeAccountAssignmentCreationStatusInput, optFns ...func(*ssoadmin.Options)) (*ssoadmin.DescribeAccountAssignmentCreationStatusOutput, error) {
	if m.describeAccountAssignmentCreationStatusFunc != nil {
		return m.describeAccountAssignmentCreationStatusFunc(ctx, params, optFns...)
	}
	return &ssoadmin.DescribeAccountAssignmentCreationStatusOutput{}, nil
}

func (m *mockSSOAdminClient) DescribeAccountAssignmentDeletionStatus(ctx context.Context, params *ssoadmin.DescribeAccountAssignmentDeletionStatusInput, optFns ...func(*ssoadmin.Options)) (*ssoadmin.DescribeAccountAssignmentDeletionStatusOutput, error) {
	if m.describeAccountAssignmentDeletionStatusFunc != nil {
		return m.describeAccountAssignmentDeletionStatusFunc(ctx, params, optFns...)
	}
	return &ssoadmin.DescribeAccountAssignmentDeletionStatusOutput{}, nil
}

var _ = Describe("SSOProvider", func() {
	var (
		idMock    *mockIdentitystoreClient
		adminMock *mockSSOAdminClient
		provider  iam.Provider
		ctx       context.Context
	)

	const (
		identityStoreID = "d-1234567890"
		ssoInstanceARN  = "arn:aws:sso:::instance/ssoins-xxx"
	)

	BeforeEach(func() {
		logger := zaptest.NewLogger(GinkgoT())
		idMock = &mockIdentitystoreClient{}
		adminMock = &mockSSOAdminClient{}
		provider = iam.NewSSOProvider(idMock, adminMock, identityStoreID, ssoInstanceARN, logger)
		ctx = context.Background()
	})

	setupUserLookup := func(userID string) {
		idMock.getUserIdFunc = func(_ context.Context, params *identitystore.GetUserIdInput, _ ...func(*identitystore.Options)) (*identitystore.GetUserIdOutput, error) {
			Expect(aws.ToString(params.IdentityStoreId)).To(Equal(identityStoreID))
			return &identitystore.GetUserIdOutput{
				UserId:          aws.String(userID),
				IdentityStoreId: aws.String(identityStoreID),
			}, nil
		}
	}

	setupUserNotFound := func() {
		idMock.getUserIdFunc = func(_ context.Context, _ *identitystore.GetUserIdInput, _ ...func(*identitystore.Options)) (*identitystore.GetUserIdOutput, error) {
			return nil, fmt.Errorf("ResourceNotFoundException: user not found")
		}
	}

	setupGroupLookup := func(groupID string) {
		idMock.getGroupIdFunc = func(_ context.Context, params *identitystore.GetGroupIdInput, _ ...func(*identitystore.Options)) (*identitystore.GetGroupIdOutput, error) {
			Expect(aws.ToString(params.IdentityStoreId)).To(Equal(identityStoreID))
			return &identitystore.GetGroupIdOutput{
				GroupId:         aws.String(groupID),
				IdentityStoreId: aws.String(identityStoreID),
			}, nil
		}
	}

	setupGroupNotFound := func() {
		idMock.getGroupIdFunc = func(_ context.Context, _ *identitystore.GetGroupIdInput, _ ...func(*identitystore.Options)) (*identitystore.GetGroupIdOutput, error) {
			return nil, fmt.Errorf("ResourceNotFoundException: group not found")
		}
	}

	Describe("GrantAccess", func() {
		It("successfully creates account assignment", func() {
			setupUserLookup("user-001")

			adminMock.createAccountAssignmentFunc = func(_ context.Context, params *ssoadmin.CreateAccountAssignmentInput, _ ...func(*ssoadmin.Options)) (*ssoadmin.CreateAccountAssignmentOutput, error) {
				Expect(aws.ToString(params.InstanceArn)).To(Equal(ssoInstanceARN))
				Expect(aws.ToString(params.PermissionSetArn)).To(Equal("arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin"))
				Expect(aws.ToString(params.PrincipalId)).To(Equal("user-001"))
				Expect(params.PrincipalType).To(Equal(ssotypes.PrincipalTypeUser))
				Expect(aws.ToString(params.TargetId)).To(Equal("123456789012"))
				Expect(params.TargetType).To(Equal(ssotypes.TargetTypeAwsAccount))
				return &ssoadmin.CreateAccountAssignmentOutput{
					AccountAssignmentCreationStatus: &ssotypes.AccountAssignmentOperationStatus{
						Status: ssotypes.StatusValuesSucceeded,
					},
				}, nil
			}

			result, err := provider.GrantAccess(ctx, iam.GrantParams{
				UserEmail:        "alice@example.com",
				PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				AccountID:        "123456789012",
				RequestID:        "req-123",
				Duration:         1 * time.Hour,
			})

			Expect(err).NotTo(HaveOccurred())
			Expect(result.PermissionSetARN).To(Equal("arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin"))
			Expect(result.PrincipalID).To(Equal("user-001"))
			Expect(result.AccountID).To(Equal("123456789012"))
		})

		It("returns error when user not found", func() {
			setupUserNotFound()

			result, err := provider.GrantAccess(ctx, iam.GrantParams{
				UserEmail:        "unknown@example.com",
				PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				AccountID:        "123456789012",
				RequestID:        "req-123",
				Duration:         1 * time.Hour,
			})

			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("user not found in Identity Store: unknown@example.com"))
			Expect(result).To(BeNil())
		})

		It("returns error when account assignment fails", func() {
			setupUserLookup("user-001")

			adminMock.createAccountAssignmentFunc = func(_ context.Context, _ *ssoadmin.CreateAccountAssignmentInput, _ ...func(*ssoadmin.Options)) (*ssoadmin.CreateAccountAssignmentOutput, error) {
				return nil, fmt.Errorf("ConflictException: assignment already exists")
			}

			result, err := provider.GrantAccess(ctx, iam.GrantParams{
				UserEmail:        "alice@example.com",
				PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				AccountID:        "123456789012",
				RequestID:        "req-123",
				Duration:         1 * time.Hour,
			})

			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("failed to create account assignment"))
			Expect(result).To(BeNil())
		})
	})

	Describe("RevokeAccess", func() {
		It("successfully deletes account assignment", func() {
			adminMock.deleteAccountAssignmentFunc = func(_ context.Context, params *ssoadmin.DeleteAccountAssignmentInput, _ ...func(*ssoadmin.Options)) (*ssoadmin.DeleteAccountAssignmentOutput, error) {
				Expect(aws.ToString(params.InstanceArn)).To(Equal(ssoInstanceARN))
				Expect(aws.ToString(params.PermissionSetArn)).To(Equal("arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin"))
				Expect(aws.ToString(params.PrincipalId)).To(Equal("user-001"))
				Expect(params.PrincipalType).To(Equal(ssotypes.PrincipalTypeUser))
				Expect(aws.ToString(params.TargetId)).To(Equal("123456789012"))
				Expect(params.TargetType).To(Equal(ssotypes.TargetTypeAwsAccount))
				return &ssoadmin.DeleteAccountAssignmentOutput{
					AccountAssignmentDeletionStatus: &ssotypes.AccountAssignmentOperationStatus{
						Status: ssotypes.StatusValuesSucceeded,
					},
				}, nil
			}

			err := provider.RevokeAccess(ctx, iam.RevokeParams{
				PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				PrincipalID:      "user-001",
				AccountID:        "123456789012",
			})
			Expect(err).NotTo(HaveOccurred())
		})

		It("returns ErrAssignmentNotFound when assignment is already deleted", func() {
			adminMock.deleteAccountAssignmentFunc = func(_ context.Context, _ *ssoadmin.DeleteAccountAssignmentInput, _ ...func(*ssoadmin.Options)) (*ssoadmin.DeleteAccountAssignmentOutput, error) {
				return &ssoadmin.DeleteAccountAssignmentOutput{
					AccountAssignmentDeletionStatus: &ssotypes.AccountAssignmentOperationStatus{
						Status:        ssotypes.StatusValuesFailed,
						RequestId:     aws.String("del-req-001"),
						FailureReason: aws.String("Received a 404 status error: EntitlementItem doesn't exist with the given entitlement key EntitlementKey{accessorId=AccessorId{value=00000000-0000-0000-0000-000000000001}}"),
					},
				}, nil
			}

			err := provider.RevokeAccess(ctx, iam.RevokeParams{
				PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				PrincipalID:      "user-001",
				AccountID:        "123456789012",
			})
			Expect(err).To(MatchError(iam.ErrAssignmentNotFound))
		})

		It("returns error on SDK failure", func() {
			adminMock.deleteAccountAssignmentFunc = func(_ context.Context, _ *ssoadmin.DeleteAccountAssignmentInput, _ ...func(*ssoadmin.Options)) (*ssoadmin.DeleteAccountAssignmentOutput, error) {
				return nil, fmt.Errorf("AccessDeniedException: not authorized")
			}

			err := provider.RevokeAccess(ctx, iam.RevokeParams{
				PermissionSetARN: "arn:aws:sso:::permissionSet/ssoins-xxx/ps-admin",
				PrincipalID:      "user-001",
				AccountID:        "123456789012",
			})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("failed to delete account assignment"))
			Expect(err.Error()).To(ContainSubstring("AccessDeniedException"))
		})
	})

	Describe("ListGroupMemberEmails", func() {
		It("returns the primary email of each user member across pages", func() {
			setupGroupLookup("group-001")
			idMock.listGroupMembershipsFunc = func(_ context.Context, params *identitystore.ListGroupMembershipsInput, _ ...func(*identitystore.Options)) (*identitystore.ListGroupMembershipsOutput, error) {
				Expect(aws.ToString(params.GroupId)).To(Equal("group-001"))
				if params.NextToken == nil {
					return &identitystore.ListGroupMembershipsOutput{
						GroupMemberships: []idtypes.GroupMembership{{MemberId: &idtypes.MemberIdMemberUserId{Value: "user-001"}}},
						NextToken:        aws.String("page-2"),
					}, nil
				}
				return &identitystore.ListGroupMembershipsOutput{
					GroupMemberships: []idtypes.GroupMembership{{MemberId: &idtypes.MemberIdMemberUserId{Value: "user-002"}}},
				}, nil
			}
			idMock.describeUserFunc = func(_ context.Context, params *identitystore.DescribeUserInput, _ ...func(*identitystore.Options)) (*identitystore.DescribeUserOutput, error) {
				switch aws.ToString(params.UserId) {
				case "user-001":
					return &identitystore.DescribeUserOutput{Emails: []idtypes.Email{
						{Value: aws.String("old@example.com")},
						{Value: aws.String("alice@example.com"), Primary: true},
					}}, nil
				default:
					return &identitystore.DescribeUserOutput{Emails: []idtypes.Email{{Value: aws.String("bob@example.com")}}}, nil
				}
			}

			emails, err := provider.ListGroupMemberEmails(ctx, "approvers")
			Expect(err).NotTo(HaveOccurred())
			Expect(emails).To(Equal([]string{"alice@example.com", "bob@example.com"}))
		})
	})

	Describe("IsGroupMember", func() {
		It("returns true when user is a member", func() {
			setupUserLookup("user-001")
			setupGroupLookup("group-001")

			idMock.listGroupMembershipsFunc = func(_ context.Context, params *identitystore.ListGroupMembershipsInput, _ ...func(*identitystore.Options)) (*identitystore.ListGroupMembershipsOutput, error) {
				Expect(aws.ToString(params.IdentityStoreId)).To(Equal(identityStoreID))
				Expect(aws.ToString(params.GroupId)).To(Equal("group-001"))
				return &identitystore.ListGroupMembershipsOutput{
					GroupMemberships: []idtypes.GroupMembership{
						{
							MembershipId: aws.String("membership-001"),
							MemberId:     &idtypes.MemberIdMemberUserId{Value: "user-001"},
						},
						{
							MembershipId: aws.String("membership-002"),
							MemberId:     &idtypes.MemberIdMemberUserId{Value: "user-999"},
						},
					},
				}, nil
			}

			isMember, err := provider.IsGroupMember(ctx, "alice@example.com", "platform-engineers")
			Expect(err).NotTo(HaveOccurred())
			Expect(isMember).To(BeTrue())
		})

		It("finds a member on a later page", func() {
			setupUserLookup("user-002")
			setupGroupLookup("group-001")
			idMock.listGroupMembershipsFunc = func(_ context.Context, params *identitystore.ListGroupMembershipsInput, _ ...func(*identitystore.Options)) (*identitystore.ListGroupMembershipsOutput, error) {
				if params.NextToken == nil {
					return &identitystore.ListGroupMembershipsOutput{
						GroupMemberships: []idtypes.GroupMembership{{MemberId: &idtypes.MemberIdMemberUserId{Value: "user-001"}}},
						NextToken:        aws.String("page-2"),
					}, nil
				}
				return &identitystore.ListGroupMembershipsOutput{
					GroupMemberships: []idtypes.GroupMembership{{MemberId: &idtypes.MemberIdMemberUserId{Value: "user-002"}}},
				}, nil
			}

			isMember, err := provider.IsGroupMember(ctx, "bob@example.com", "approvers")
			Expect(err).NotTo(HaveOccurred())
			Expect(isMember).To(BeTrue())
		})

		It("returns false when user is not a member", func() {
			setupUserLookup("user-002")
			setupGroupLookup("group-001")

			idMock.listGroupMembershipsFunc = func(_ context.Context, _ *identitystore.ListGroupMembershipsInput, _ ...func(*identitystore.Options)) (*identitystore.ListGroupMembershipsOutput, error) {
				return &identitystore.ListGroupMembershipsOutput{
					GroupMemberships: []idtypes.GroupMembership{
						{
							MembershipId: aws.String("membership-001"),
							MemberId:     &idtypes.MemberIdMemberUserId{Value: "user-001"},
						},
					},
				}, nil
			}

			isMember, err := provider.IsGroupMember(ctx, "bob@example.com", "platform-engineers")
			Expect(err).NotTo(HaveOccurred())
			Expect(isMember).To(BeFalse())
		})

		It("returns error when user not found", func() {
			setupUserNotFound()

			isMember, err := provider.IsGroupMember(ctx, "unknown@example.com", "platform-engineers")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("user not found in Identity Store: unknown@example.com"))
			Expect(isMember).To(BeFalse())
		})

		It("returns error when group not found", func() {
			setupUserLookup("user-001")
			setupGroupNotFound()

			isMember, err := provider.IsGroupMember(ctx, "alice@example.com", "nonexistent-group")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("group not found in Identity Store: nonexistent-group"))
			Expect(isMember).To(BeFalse())
		})
	})
})
