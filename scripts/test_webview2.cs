using System;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

static class PlayletProbe
{
    [STAThread]
    static int Main(string[] args)
    {
        string origin = args[0];
        bool delivered = false;
        using (var form = new Form { Width = 800, Height = 600, ShowInTaskbar = false, Opacity = 0 })
        using (var view = new WebView2 { Dock = DockStyle.Fill })
        using (var timer = new Timer { Interval = 100000 })
        {
            form.Controls.Add(view);
            timer.Tick += delegate { Console.Error.WriteLine("WebView2 timed out"); form.Close(); };
            form.Shown += async delegate {
                try
                {
                    var options = new CoreWebView2EnvironmentOptions(
                        "--disable-background-networking --disable-component-update --disable-sync " +
                        "--proxy-server=127.0.0.1:9 --proxy-bypass-list=127.0.0.1");
                    var env = await CoreWebView2Environment.CreateAsync(null, args[1], options);
                    Console.WriteLine("WebView2 runtime " + env.BrowserVersionString);
                    await view.EnsureCoreWebView2Async(env);
                    var web = view.CoreWebView2;
                    web.AddWebResourceRequestedFilter("*", CoreWebView2WebResourceContext.All);
                    web.WebResourceRequested += (sender, e) => {
                        if (!e.Request.Uri.StartsWith(origin, StringComparison.Ordinal))
                            e.Response = env.CreateWebResourceResponse(null, 403, "Local probe only", "");
                    };
                    web.WebResourceResponseReceived += (sender, e) => {
                        if (!e.Request.Uri.StartsWith(origin, StringComparison.Ordinal)) return;
                        Console.WriteLine("{0} {1} {2}", e.Response.StatusCode, e.Request.Method, e.Request.Uri);
                        if (e.Request.Method == "POST" && e.Request.Uri == origin + "result")
                        {
                            delivered = e.Response.StatusCode == 200;
                            form.BeginInvoke(new Action(form.Close));
                        }
                    };
                    web.NavigationCompleted += (sender, e) => {
                        if (!e.IsSuccess)
                        {
                            Console.Error.WriteLine("Navigation failed: " + e.WebErrorStatus);
                            form.BeginInvoke(new Action(form.Close));
                        }
                    };
                    web.Navigate(origin);
                }
                catch (Exception error)
                {
                    Console.Error.WriteLine(error);
                    form.Close();
                }
            };
            timer.Start();
            Application.Run(form);
        }
        return delivered ? 0 : 1;
    }
}
