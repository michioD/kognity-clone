We're starting a slightly different regime for how this platform will function

deploy the platform directly instead of using docker. I want zero overhead. So scrap the containerization stuff in my cicd pipeline. I want cicd to be lightning fast.

courses/topics will be added in by the student manually

The student clicks on a topic. It has an upload box for you to dump material in (zip files, textbooks, exercise sheets). A single high context agent will search through the material and identify if it has found new material and new questions. It'll take screenshots of these questions, rate their difficulty, then make a suggested already existing sub topic it can go under or make a new topic/sub topic entirely and between which existing subtopics/topics this new topic should squeeze inbetween. The student will click accept one of these 2 options (but this should only happen if the agent is unsure). 

The platform is centralised around this exercise bank that assesses your weaknesses. 

Topics and subtopics should be numbered like so:

topic 1 derivative
    subtopic 2.1 chain rule
topic 2 integration
    subtopic 2.1 u substitution
    subtopic 2.2 partial integration

Once these exercises are allocated to a subtopic, it'll translate the screen shot to .typ markup language and render it. The screenshot of the original exercise will be hidden/shown when the student clicks on the rendered version of the excercises like a button. 

In each subtopic there'll be a reference sheet written in .typ and rendered in typst 

The strength bar will have a more satisifying dimension to it. A green bar only identifies if its enough
for today to not forget what you've learnt in that topic for the short term (eg if youve solved 10 or so questions). It at first looked as if those were the only 10 questions and these 10 questions youve already solved will appear faded with a little check mark on the upper right corner on each of them. There'll be a button to go for mastery mode in the subtopic after you greened it and thus reveals . It'll start filling an overlapping glittery golden bar meaning you're going for more mastery but this golden bar being full will represent diminishing returns of studying that topic. 

I want each subtopic to hold a lot of questions like 25+. Do this but make the UI so I dont have to do so much scrolling.

As a rule of thumb subtopics should have 25 questions each. A full course should have a bank of about 400 questions but not more than that. This is just the vision I have for the platform not a strict requirement (so engineer it that it can handle this kind of load).