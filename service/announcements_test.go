package service

import (
	"testing"

	"github.com/tigerowo/infinite-canvas/model"
)

func TestAnnouncementLinksAndDismissalVersion(t *testing.T) {
	if err := validateAnnouncementSetting(nil); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{"https://example.com/news", "/recharge", ""} {
		s := &model.AnnouncementSetting{Enabled: true, Items: []model.Announcement{{Enabled: true, Text: "公告", LinkURL: link}}}
		if err := validateAnnouncementSetting(s); err != nil {
			t.Fatalf("valid link %q: %v", link, err)
		}
	}
	for _, link := range []string{"javascript:alert(1)", "data:text/html,test", "//other.invalid", "/\\other.invalid", "https://user:password@example.com", "https://example.com\n/path"} {
		s := &model.AnnouncementSetting{Items: []model.Announcement{{Text: "公告", LinkURL: link}}}
		if err := validateAnnouncementSetting(s); err == nil {
			t.Fatalf("unsafe link accepted: %q", link)
		}
	}
	s := &model.AnnouncementSetting{Enabled: true, Items: []model.Announcement{{Enabled: true, Text: "第一条公告"}}, Revision: "client-controlled"}
	if err := validateAnnouncementSetting(s); err != nil {
		t.Fatal(err)
	}
	first := s.Revision
	s.Revision = "forged"
	if err := validateAnnouncementSetting(s); err != nil || s.Revision != first {
		t.Fatal("unchanged content lost its dismissal version")
	}
	s.Items[0].Text = "更新后的公告"
	if err := validateAnnouncementSetting(s); err != nil || s.Revision == first {
		t.Fatal("new content retained the old dismissal version")
	}
	empty := &model.AnnouncementSetting{Enabled: false}
	if err := validateAnnouncementSetting(empty); err != nil || empty.Enabled || empty.Items == nil {
		t.Fatal("explicitly hidden/empty announcements were not retained")
	}
}
