package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"go-newpost/scraper"
)

// seenRetentionDays는 알림 기록 보관 기간이다. 조회 기간(recentDays)보다 길어야 재알림이 생기지 않는다.
const seenRetentionDays = 30

// seenPosts는 이미 알림을 보낸 공고 기록이다. (공고 키 -> 게시일)
type seenPosts map[string]string

// postKey는 removeDuplicates와 같은 기준(제목+날짜)으로 공고를 식별한다.
func postKey(post scraper.Post) string {
	return post.Title + post.PublishDate
}

// loadSeen은 기록 파일을 읽는다. 파일이 없으면(첫 실행) 빈 기록을 반환한다.
func loadSeen(path string) (seenPosts, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return seenPosts{}, nil
	}
	if err != nil {
		return nil, err
	}
	seen := seenPosts{}
	if err := json.Unmarshal(data, &seen); err != nil {
		return nil, fmt.Errorf("failed to parse %s: %w", path, err)
	}
	return seen, nil
}

func (s seenPosts) save(path string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// unseen은 아직 알림을 보내지 않은 공고만 반환한다.
func (s seenPosts) unseen(posts []scraper.Post) []scraper.Post {
	var result []scraper.Post
	for _, post := range posts {
		if _, ok := s[postKey(post)]; !ok {
			result = append(result, post)
		}
	}
	return result
}

// prune은 보관 기간이 지난 기록을 지운다.
func (s seenPosts) prune(now time.Time) {
	cutoff := now.AddDate(0, 0, -seenRetentionDays).Format("2006-01-02")
	for key, date := range s {
		if date < cutoff {
			delete(s, key)
		}
	}
}
