package files

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/runnelhq/runnel/internal/search"
	"github.com/runnelhq/runnel/internal/server/reply"
)

// searchTimeout ends a search in the project; the result so far counts as truncated.
const searchTimeout = 5 * time.Second

// searchSlots limits the searches running at the same time.
var searchSlots = make(chan struct{}, 4)

// Search answers GET /search (E28, mockup design/mockups/e28-search.html): the matches of
// a text or regular expression in the text files of the project. Parameters: q (the
// text), case, word and regex ("1" turns them on), files (globs separated by commas,
// "!" excludes). A query that cannot be searched answers 400 with the reason.
func (api *API) Search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	opts := search.Options{
		Query:         q.Get("q"),
		CaseSensitive: q.Get("case") == "1",
		Word:          q.Get("word") == "1",
		Regex:         q.Get("regex") == "1",
		Files:         q.Get("files"),
	}
	if len(opts.Files) > 4*search.MaxQuery {
		reply.Error(w, http.StatusBadRequest, "the filter is too long")
		return
	}
	select {
	case searchSlots <- struct{}{}:
		defer func() { <-searchSlots }()
	default:
		reply.Error(w, http.StatusTooManyRequests, "too many searches at the same time; try again")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), searchTimeout)
	defer cancel()
	res, err := search.Search(ctx, api.Proj.Root.FS(), opts, search.DefaultLimits)
	if qe, ok := errors.AsType[*search.ErrQuery](err); ok {
		reply.Error(w, http.StatusBadRequest, qe.Msg)
		return
	}
	if err != nil {
		reply.Err(w, err)
		return
	}
	reply.JSON(w, http.StatusOK, res)
}
