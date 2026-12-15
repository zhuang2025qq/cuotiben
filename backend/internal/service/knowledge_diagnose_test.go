package service

import "testing"

func TestRequiresQuestionFigure(t *testing.T) {
	tests := []struct {
		stem string
		want bool
	}{
		{stem: "请用量角器测量下面角的度数，并写出结果。", want: true},
		{stem: "观察下图，求角 A 的度数。", want: true},
		{stem: "一个角的度数是 40 度，它比直角小多少度？", want: false},
	}
	for _, tt := range tests {
		if got := requiresQuestionFigure(tt.stem); got != tt.want {
			t.Errorf("requiresQuestionFigure(%q) = %t, want %t", tt.stem, got, tt.want)
		}
	}
}
