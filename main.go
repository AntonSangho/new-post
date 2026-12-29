package main

import (
	"errors"
	"fmt"
	"log"
	"sort"
	"time"

	"go-newpost/config"
	"go-newpost/scraper"
	"go-newpost/telegram"
)

const (
	recentDays = 7
	seenFile   = "seen_posts.json"
	// batchSize는 메시지 하나에 담는 최대 공고 수다. (텔레그램 메시지 길이 제한)
	batchSize = 10
)

type notifier interface {
	SendNewPosts(posts []scraper.Post) error
}

type Monitor struct {
	telegram notifier
	config   *config.Config
	seenPath string
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	if cfg.TelegramBotToken == "" {
		log.Fatal("TELEGRAM_BOT_TOKEN is required")
	}

	if cfg.TelegramChatID == 0 {
		log.Fatal("TELEGRAM_CHAT_ID is required")
	}

	if len(cfg.TargetURLs) == 0 {
		log.Fatal("TARGET_URL is required")
	}

	monitor, err := NewMonitor(cfg)
	if err != nil {
		log.Fatalf("Failed to create monitor: %v", err)
	}

	log.Printf("Monitoring %d URLs: %v", len(cfg.TargetURLs), cfg.TargetURLs)
	
	if err := monitor.CheckForNewPosts(); err != nil {
		log.Fatalf("Monitor failed: %v", err)
	}
	
	log.Println("Monitor completed successfully")
}

func NewMonitor(cfg *config.Config) (*Monitor, error) {
	telegramBot, err := telegram.New(cfg.TelegramBotToken, cfg.TelegramChatID)
	if err != nil {
		return nil, err
	}

	return &Monitor{
		telegram: telegramBot,
		config:   cfg,
		seenPath: seenFile,
	}, nil
}

// CheckForNewPosts는 아직 알리지 않은 공고만 전송한다. 새 공고가 없으면 아무것도 보내지 않는다.
func (m *Monitor) CheckForNewPosts() error {
	log.Println("Checking for recent posts...")

	seen, err := loadSeen(m.seenPath)
	if err != nil {
		return err
	}

	var allPosts []scraper.Post
	failed := 0

	// 각 URL에 대해 스크래핑 실행
	for i, url := range m.config.TargetURLs {
		log.Printf("Scraping URL %d/%d: %s", i+1, len(m.config.TargetURLs), url)
		
		s := scraper.New(url)
		posts, err := s.GetRecentPosts(recentDays)
		if err != nil {
			log.Printf("Failed to scrape URL %s: %v", url, err)
			failed++
			continue // 하나 실패해도 다른 URL은 계속 처리
		}
		
		log.Printf("Found %d posts from %s", len(posts), url)
		allPosts = append(allPosts, posts...)
	}

	// 새 공고가 없으면 조용히 끝나므로, 전부 실패한 경우는 실행 실패로 드러낸다
	if failed == len(m.config.TargetURLs) {
		return errors.New("all target URLs failed")
	}

	// 날짜순으로 정렬 (최신순)
	sort.Slice(allPosts, func(i, j int) bool {
		return allPosts[i].PublishDate > allPosts[j].PublishDate
	})

	// 중복 제거 (같은 제목+날짜)
	allPosts = removeDuplicates(allPosts)

	newPosts := seen.unseen(allPosts)
	log.Printf("Found %d recent posts (last %d days), %d new", len(allPosts), recentDays, len(newPosts))

	seen.prune(time.Now())

	// 전송에 성공한 공고만 기록해, 실패한 공고는 다음 실행에서 다시 시도한다
	for start := 0; start < len(newPosts); start += batchSize {
		batch := newPosts[start:min(start+batchSize, len(newPosts))]
		if err := m.telegram.SendNewPosts(batch); err != nil {
			return err
		}
		for _, post := range batch {
			seen[postKey(post)] = post.PublishDate
		}
		if err := seen.save(m.seenPath); err != nil {
			return fmt.Errorf("failed to save seen posts: %w", err)
		}
	}

	return nil
}

func removeDuplicates(posts []scraper.Post) []scraper.Post {
	seen := make(map[string]bool)
	var result []scraper.Post
	
	for _, post := range posts {
		// 제목+날짜로 중복 체크 (소스는 제외)
		key := postKey(post)
		if !seen[key] {
			seen[key] = true
			result = append(result, post)
		}
	}
	
	return result
}
