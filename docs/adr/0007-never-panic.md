# Never panic

The server must stay up for every client, so our code never panics: `unwrap`, `expect`, `panic!`, indexing and similar are denied by lint outside tests, and failures are errors. This departs from Microsoft's guideline that detected bugs should panic. A panic inside a dependency still cannot take the server down, because each request runs in its own task and the failure becomes an error answer for that request.
