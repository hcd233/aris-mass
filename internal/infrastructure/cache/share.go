// Package cache 分享缓存操作
package cache

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	sessionvo "github.com/hcd233/aris-mass/internal/domain/session/vo"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/redis/go-redis/v9"
	"github.com/samber/lo"
	"go.uber.org/zap"
)

// shareRecord 分享记录（存储在 Redis Sorted Set 的 member 中）
type shareRecord struct {
	ShareID   string `json:"shareId"`
	SessionID uint   `json:"sessionId"`
	CreatedAt int64  `json:"createdAt"`
	TTL       int64  `json:"ttl"`
}

// ShareCache 分享缓存操作接口
type ShareCache interface {
	CreateShare(ctx context.Context, userID, sessionID uint, ttl time.Duration) (string, time.Time, error)
	GetShareSessionID(ctx context.Context, shareID string) (uint, error)
	DeleteShare(ctx context.Context, userID uint, shareID string) error
	DeleteSessionShares(ctx context.Context, sessionID uint) error
	ListUserShares(ctx context.Context, userID uint, page, pageSize int) ([]*dto.ShareItem, *model.PageInfo, error)
	GetSessionShareID(ctx context.Context, sessionID uint) (string, error)
	GetSessionShareIDs(ctx context.Context, sessionIDs []uint) (map[uint]string, error)
}

type shareCache struct {
	cache *redis.Client
}

// NewShareCache 创建分享缓存操作实例
func NewShareCache(cache *redis.Client) ShareCache {
	return &shareCache{cache: cache}
}

// CreateShare 创建分享链接
//
// 通过 Lua 脚本原子完成「会话无活跃分享 → 占位 share key → 写会话索引与用户索引」，
// 并发创建只会有一个成功，其余返回 ErrDataExists。
func (s *shareCache) CreateShare(ctx context.Context, userID, sessionID uint, ttl time.Duration) (string, time.Time, error) {
	if sessionID == 0 {
		return "", time.Time{}, ierr.New(ierr.ErrValidation, "sessionID must be greater than 0")
	}
	if ttl <= 0 {
		return "", time.Time{}, ierr.New(ierr.ErrValidation, "ttl must be greater than 0")
	}

	now := time.Now()
	expiresAt := now.Add(ttl)
	ttlMs := ttl.Milliseconds()
	sessionSharesKey := fmt.Sprintf(constant.SessionSharesKeyTemplate, sessionID)
	userSharesKey := fmt.Sprintf(constant.UserSharesKeyTemplate, userID)

	for length := constant.ShareIDMinLen; length <= constant.ShareIDMaxLen; length++ {
		for range constant.ShareIDMaxAttemptsPerLen {
			shareID, genErr := sessionvo.GenerateShareID(sessionID, length)
			if genErr != nil {
				return "", time.Time{}, genErr
			}
			recordJSON, marshalErr := sonic.MarshalString(&shareRecord{
				ShareID:   shareID,
				SessionID: sessionID,
				CreatedAt: now.Unix(),
				TTL:       int64(ttl.Seconds()),
			})
			if marshalErr != nil {
				return "", time.Time{}, ierr.Wrap(ierr.ErrInternal, marshalErr, "failed to marshal share record")
			}
			shareKey := fmt.Sprintf(constant.ShareKeyTemplate, shareID)
			result, runErr := s.cache.Eval(ctx, constant.LuaCreateShare,
				[]string{shareKey, sessionSharesKey, userSharesKey},
				sessionID, ttlMs, shareID, now.Unix(), recordJSON,
			).Text()
			if runErr != nil {
				return "", time.Time{}, ierr.Wrap(ierr.ErrInternal, runErr, "failed to create share")
			}
			switch result {
			case constant.ShareCreateResultExists:
				return "", time.Time{}, ierr.New(ierr.ErrDataExists, "session already has an active share")
			case constant.ShareCreateResultCollision:
				continue
			case constant.ShareCreateResultOK:
				return shareID, expiresAt, nil
			default:
				return "", time.Time{}, ierr.New(ierr.ErrInternal, "unexpected share create result")
			}
		}
	}
	return "", time.Time{}, ierr.New(ierr.ErrInternal, "failed to reserve unique shareID after retries")
}

// GetShareSessionID 获取分享链接对应的 sessionID
func (s *shareCache) GetShareSessionID(ctx context.Context, shareID string) (uint, error) {
	key := fmt.Sprintf(constant.ShareKeyTemplate, shareID)
	val, err := s.cache.Get(ctx, key).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return 0, ierr.New(ierr.ErrDataNotExists, "share link not found or expired")
		}
		return 0, ierr.Wrap(ierr.ErrInternal, err, "failed to get share")
	}

	sessionID, parseErr := strconv.ParseUint(val, constant.DecimalBase, constant.ParseIntBitSize)
	if parseErr != nil {
		return 0, ierr.Wrap(ierr.ErrInternal, parseErr, "failed to parse session ID from share")
	}
	if sessionID == 0 {
		// 兜底：防御 GORM 零值 where 条件被忽略导致返回错位 session
		return 0, ierr.New(ierr.ErrInternal, "share record has invalid session id")
	}

	return uint(sessionID), nil
}

// DeleteShare 删除分享链接（含归属校验）
func (s *shareCache) DeleteShare(ctx context.Context, userID uint, shareID string) error {
	userSharesKey := fmt.Sprintf(constant.UserSharesKeyTemplate, userID)

	// 从用户维度的 sorted set 中查找该 shareID 对应的 member
	members, err := s.cache.ZRange(ctx, userSharesKey, 0, -1).Result()
	if err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, "failed to lookup user shares")
	}

	targetMember, found := lo.Find(members, func(m string) bool {
		var record shareRecord
		if unmarshalErr := sonic.Unmarshal([]byte(m), &record); unmarshalErr != nil {
			return false
		}
		return record.ShareID == shareID
	})
	if !found {
		return ierr.New(ierr.ErrDataNotExists, "share link not found or not owned by user")
	}
	var targetRecord shareRecord
	//nolint:errcheck // already verified by lo.Find predicate above
	sonic.Unmarshal([]byte(targetMember), &targetRecord)

	sessionSharesKey := fmt.Sprintf(constant.SessionSharesKeyTemplate, targetRecord.SessionID)
	sessionShareIDs, membersErr := s.cache.SMembers(ctx, sessionSharesKey).Result()
	if membersErr != nil {
		return ierr.Wrap(ierr.ErrInternal, membersErr, "failed to list session shares")
	}

	pipe := s.cache.Pipeline()
	for _, id := range sessionShareIDs {
		pipe.Del(ctx, fmt.Sprintf(constant.ShareKeyTemplate, id))
	}
	pipe.Del(ctx, fmt.Sprintf(constant.ShareKeyTemplate, shareID))
	pipe.ZRem(ctx, userSharesKey, targetMember)
	pipe.Del(ctx, sessionSharesKey)

	if _, execErr := pipe.Exec(ctx); execErr != nil {
		return ierr.Wrap(ierr.ErrInternal, execErr, "failed to delete share")
	}
	return nil
}

// DeleteSessionShares 删除某个会话的全部分享链接（会话被删除时调用）。
func (s *shareCache) DeleteSessionShares(ctx context.Context, sessionID uint) error {
	sessionSharesKey := fmt.Sprintf(constant.SessionSharesKeyTemplate, sessionID)
	members, err := s.cache.SMembers(ctx, sessionSharesKey).Result()
	if err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, "failed to list session shares")
	}
	if len(members) == 0 {
		return nil
	}
	pipe := s.cache.Pipeline()
	for _, shareID := range members {
		pipe.Del(ctx, fmt.Sprintf(constant.ShareKeyTemplate, shareID))
	}
	pipe.Del(ctx, sessionSharesKey)
	if _, execErr := pipe.Exec(ctx); execErr != nil {
		return ierr.Wrap(ierr.ErrInternal, execErr, "failed to delete session shares")
	}
	return nil
}

// ListUserShares 获取用户的所有分享链接（含 retention 窗口内已过期条目）
func (s *shareCache) ListUserShares(ctx context.Context, userID uint, page, pageSize int) ([]*dto.ShareItem, *model.PageInfo, error) {
	userSharesKey := fmt.Sprintf(constant.UserSharesKeyTemplate, userID)
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}

	now := time.Now()
	retentionStart := now.Add(-constant.ShareExpiredRetention)
	minCreatedAt := now.Add(-constant.ShareTTLNeverExpire - constant.ShareExpiredRetention).Unix()
	minScore := strconv.FormatInt(minCreatedAt, constant.DecimalBase)
	zTotal, countErr := s.cache.ZCount(ctx, userSharesKey, minScore, constant.RedisZRangePositiveInfinity).Result()
	if countErr != nil {
		return nil, nil, ierr.Wrap(ierr.ErrInternal, countErr, "failed to count user shares")
	}

	wanted := page * pageSize
	validItems, fullyScanned, collectErr := s.collectUserShares(ctx, userSharesKey, minScore, zTotal, pageSize, wanted, now, retentionStart)
	if collectErr != nil {
		return nil, nil, collectErr
	}

	total := zTotal
	if fullyScanned {
		total = int64(len(validItems))
	}

	start := (page - 1) * pageSize
	items := []*dto.ShareItem{}
	if start < len(validItems) {
		end := start + pageSize
		end = min(end, len(validItems))
		items = validItems[start:end]
	}

	pageInfo := &model.PageInfo{
		Page:     page,
		PageSize: pageSize,
		Total:    total,
	}
	return items, pageInfo, nil
}

func (s *shareCache) collectUserShares(ctx context.Context, userSharesKey, minScore string, zTotal int64, pageSize, wanted int, now, retentionStart time.Time) ([]*dto.ShareItem, bool, error) {
	scanCount := pageSize
	scanCount = max(scanCount, constant.ShareListScanChunkSize)
	validItems := make([]*dto.ShareItem, 0, wanted)
	offset := int64(0)
	fullyScanned := false
	staleMembers := make([]string, 0)

	for len(validItems) < wanted && offset < zTotal {
		results, zErr := s.cache.ZRevRangeByScore(ctx, userSharesKey, &redis.ZRangeBy{
			Max:    constant.RedisZRangePositiveInfinity,
			Min:    minScore,
			Offset: offset,
			Count:  int64(scanCount),
		}).Result()
		if zErr != nil {
			return nil, false, ierr.Wrap(ierr.ErrInternal, zErr, "failed to list user shares")
		}
		if len(results) == 0 {
			fullyScanned = true
			break
		}
		offset += int64(len(results))
		if offset >= zTotal || len(results) < scanCount {
			fullyScanned = true
		}

		scanRecords := lo.FilterMap(results, func(result string, _ int) (shareScanRecord, bool) {
			var record shareRecord
			if unmarshalErr := sonic.Unmarshal([]byte(result), &record); unmarshalErr != nil {
				return shareScanRecord{}, false
			}
			return shareScanRecord{raw: result, record: record}, true
		})

		batchStale, batchErr := s.batchFilterShares(ctx, scanRecords, &validItems, now, retentionStart)
		if batchErr != nil {
			return nil, false, batchErr
		}
		staleMembers = append(staleMembers, batchStale...)
	}

	// 扫描结束后再清理：分批扫描依赖 ZSET 偏移量，边扫边删会让后续偏移跳过未读成员。
	if len(staleMembers) > 0 {
		members := make([]any, len(staleMembers))
		for i, m := range staleMembers {
			members[i] = m
		}
		if remErr := s.cache.ZRem(ctx, userSharesKey, members...).Err(); remErr != nil {
			logger.WithCtx(ctx).Warn("[ShareCache] Failed to prune stale share entries", zap.Error(remErr))
		}
	}

	return validItems, fullyScanned, nil
}

type shareScanRecord struct {
	raw    string
	record shareRecord
}

func (s *shareCache) batchFilterShares(ctx context.Context, records []shareScanRecord, validItems *[]*dto.ShareItem, now, retentionStart time.Time) ([]string, error) {
	pipe := s.cache.Pipeline()
	existsCmds := make([]*redis.IntCmd, len(records))
	for i, rec := range records {
		shareKey := fmt.Sprintf(constant.ShareKeyTemplate, rec.record.ShareID)
		existsCmds[i] = pipe.Exists(ctx, shareKey)
	}
	if _, pipeErr := pipe.Exec(ctx); pipeErr != nil && !errors.Is(pipeErr, redis.Nil) {
		return nil, ierr.Wrap(ierr.ErrInternal, pipeErr, "failed to batch check share keys")
	}

	staleMembers := make([]string, 0)
	newItems := lo.FilterMap(records, func(rec shareScanRecord, i int) (*dto.ShareItem, bool) {
		item := shareRecordToItem(rec.record, existsCmds[i].Val(), now, retentionStart)
		if item == nil {
			staleMembers = append(staleMembers, rec.raw)
			return nil, false
		}
		return item, true
	})
	*validItems = append(*validItems, newItems...)
	return staleMembers, nil
}

func shareRecordToItem(r shareRecord, exists int64, now, retentionStart time.Time) *dto.ShareItem {
	createdAt := time.Unix(r.CreatedAt, 0)
	ttl := time.Duration(r.TTL) * time.Second
	if ttl <= 0 {
		ttl = constant.ShareTTLDefault
	}
	expiresAt := createdAt.Add(ttl)
	if expiresAt.Before(retentionStart) {
		return nil
	}
	if exists == 0 && !expiresAt.Before(now) {
		return nil
	}
	return &dto.ShareItem{
		ShareID:   r.ShareID,
		SessionID: r.SessionID,
		CreatedAt: createdAt,
		ExpiresAt: expiresAt,
	}
}

func (s *shareCache) GetSessionShareID(ctx context.Context, sessionID uint) (string, error) {
	key := fmt.Sprintf(constant.SessionSharesKeyTemplate, sessionID)
	members, err := s.cache.SMembers(ctx, key).Result()
	if err != nil {
		return "", ierr.Wrap(ierr.ErrInternal, err, "failed to get session share ID")
	}
	if len(members) == 0 {
		return "", nil
	}
	return members[0], nil
}

// GetSessionShareIDs 批量获取会话的活跃分享 ID，未分享的会话不会出现在返回 map 中。
func (s *shareCache) GetSessionShareIDs(ctx context.Context, sessionIDs []uint) (map[uint]string, error) {
	shareIDs := make(map[uint]string, len(sessionIDs))
	if len(sessionIDs) == 0 {
		return shareIDs, nil
	}

	pipe := s.cache.Pipeline()
	commands := make([]*redis.StringSliceCmd, len(sessionIDs))
	for i, sessionID := range sessionIDs {
		key := fmt.Sprintf(constant.SessionSharesKeyTemplate, sessionID)
		commands[i] = pipe.SMembers(ctx, key)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return nil, ierr.Wrap(ierr.ErrInternal, err, "failed to batch get session share IDs")
	}

	for i, command := range commands {
		members, err := command.Result()
		if err != nil {
			return nil, ierr.Wrap(ierr.ErrInternal, err, "failed to read batch session share ID")
		}
		if len(members) > 0 {
			shareIDs[sessionIDs[i]] = members[0]
		}
	}
	return shareIDs, nil
}
