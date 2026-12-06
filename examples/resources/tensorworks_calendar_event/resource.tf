# a standup every weekday at 9:30 in the calendar's time zone
resource "tensorworks_calendar_event" "example" {
  project_id  = tensorworks_project.example.id
  calendar_id = tensorworks_calendar.example.id
  title       = "Standup"
  start       = "2027-01-04T09:30"
  end         = "2027-01-04T09:45"
  recurrence  = "FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR"
  reminders   = [5]
  link        = "https://meet.example.com/standup"
}
