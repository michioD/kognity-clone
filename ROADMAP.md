# Exam release roadmap

Target December 20–22, 2026. Preserve direct deployment and the existing exercise library and practice tools.

## Available in this checkout

- Today opens a study exercise immediately. Edit a course to record its next exam date. Due reviews gain priority, with further weight for a nearby exam. Study accepts self-reports and optional typed work. Results persist across restarts. Assisted work or uncertain correctness can bring a review forward and provides no additional independent evidence.
- Upload a searchable PDF through the course library. The local scan recognizes labelled statements and conventional exam numbering, preserves source pages, uses PDF bookmarks to place exercises, and skips byte-identical copies even when renamed. Exercises from unstructured PDFs remain available under Practice when there is no reliable topic signal. With Gemini configured, native passages supply the first extraction input, with page images for sparse pages and persistent checkpoints between batches.
- Quick practice serves short multiple-choice checks for Computer Hardware and Reinforcement Learning. Each answer gives a short explanation, with missed ideas revisited after other questions. It uses no model calls. First-try correct answers on two distinct questions per skill can add up to five course mastery points.
- Exercise statements in Study and Practice prefer real Typst, with the original PDF crop visible for locally extracted exercises. Existing raw-block imports get the same display without rewriting the bank. Course creation only requires a name.
- Analytics shows the remaining estimated Gemini budget. The default limit is $10 per UTC calendar month. Set `GEMINI_MONTHLY_BUDGET_USD=0` for local-only PDF study and self-assessment. Bank/scorer requests leave some headroom for assessment and tutoring. Unknown prices, ambiguous transport failures and incomplete usage are handled conservatively. Use provider billing to check actual charges and credit eligibility.

## Verified

- A 50-page bundle assembled from real [MIT OpenCourseWare 18.06 exams and solutions](https://ocw.mit.edu/courses/18-06-linear-algebra-spring-2010/resources/exams/) indexed all 19 top-level questions in 0.70 s without bookmarks and 0.69 s with bookmarks on the development machine. No solution-page exercises and no paid calls were recorded in either run. The bookmarked edition produced four topic groups. This checks question boundaries by source page and heading. The crop can end at the first page of a multi-page exercise. Open the source PDF to read the continuation.
- The automated 50-page generated course fixture checks exercise count, topic reuse, page provenance, exclusion of inline solutions, and renamed duplicate uploads. Tests cover persistent self-assessment, uncertain outcomes, exam priority, due reviews after several days, concurrent Gemini reservations, and zero dispatch at the estimated cap.
- Go tests and the production frontend build pass. A live local frontend against temporary storage with a zero Gemini budget verified the Start Studying entry, proxied selector, assessment submission, progress update and source PDF. Timing is local wall time for the HTTP upload and background job, excluding preparation of the PDFs.

- A local scan of the 1,105-page CS:APP upload detected 230 labelled practice problems and 177 numbered homework problems in about seven seconds on T480. The PDF outlines supply chapter placement. No model calls were needed. The importer skips narrative references to other questions in this layout. A source link covers continuations beyond the start-page crop.

## Next

Upload the actual January exam materials and check a representative sample against the source before relying on extraction. Prioritize defects in problem boundaries and mathematical fidelity. The local path currently needs searchable PDF text with recognizable exercise headings or quiz numbering. Mixed scans, handwriting, automatic semantic placement without Gemini, matching solution pages to exercises, and live Gemini billing reconciliation still need verification or implementation. The log records all self-assessment evidence; legacy curriculum rollups still use their original grading model.

After examinations, resume tutoring diagnosis, handwritten accuracy, prerequisite mapping, the atlas and research features according to `VISION.md`.

Reproduce the local checks with `go test ./...` from `backend/` and `npm run build` from `frontend/`. Start the existing native app with `./start.sh` at the repository root. Add the exam date from the course's Edit course menu and use Start Studying. For coursework that fails local extraction, capture the failing format and expected problem boundaries before extending the importer. When a Gemini-enabled test is authorized, check the Analytics budget against Google billing alongside extraction accuracy.
